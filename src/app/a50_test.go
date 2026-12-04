package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 1a: a model that answers 400 "requires tools" is unusable for chat: the run moves to another model.
func TestModelNeedingToolsIsDroppedAndNextModelServes(t *testing.T) {
	var badHits, goodHits int
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		badHits++
		w.WriteHeader(400)
		w.Write([]byte(`{"error":{"message":"This model requires a non-empty 'tools' array","code":400}}`))
	}))
	defer bad.Close()
	good := httptest.NewServer(ok("hello"))
	defer good.Close()
	g := testGW(t)
	setup(g, []Provider{
		{ID: "p1", BaseURL: bad.URL, Enabled: true, LimitScope: "model", RotateAccounts: true, CooldownSec: 60},
		{ID: "p2", BaseURL: good.URL, Enabled: true, LimitScope: "model", RotateAccounts: true, CooldownSec: 60},
	}, []Account{{ID: "a", Provider: "p1", Label: "A", Key: "K1", Enabled: true}, {ID: "b", Provider: "p2", Label: "B", Key: "K2", Enabled: true}},
		map[string][]string{"p1": {"deepseek-v3"}, "p2": {"qwen3-coder-480b"}})
	_ = goodHits
	for i := 0; i < 3; i++ { // a run asks again and again: the bad model must be asked once, not every time
		w := post(g, "auto", false)
		if w.Code != 200 {
			t.Fatalf("round %d: the good model must serve, got %d %s", i, w.Code, w.Body.String())
		}
	}
	if badHits > 1 {
		t.Fatalf("a model that said it needs tools was asked %d times", badHits)
	}
	if !g.dropped["p1/deepseek-v3"] {
		t.Fatal("the model must be marked unusable")
	}
	for _, body := range []string{`{"error":"tools array is required"}`, `{"error":{"message":"this model requires a non-empty \"tools\" array"}}`} {
		if _, gone := unusableModelSignal("openrouter", 400, body); !gone {
			t.Fatalf("not recognised: %s", body)
		}
	}
	// a 400 about our own request is not a reason to drop a model
	if _, gone := unusableModelSignal("openrouter", 400, `{"error":{"message":"messages: field required"}}`); gone {
		t.Fatal("an ordinary 400 must not drop the model")
	}
}

// 1b: a model that answers 200 with text is parked for a long time, not retried in a minute.
func TestNonJSONModelIsParkedLong(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("sorry, I can only talk plain text"))
	}))
	defer bad.Close()
	good := httptest.NewServer(ok("x"))
	defer good.Close()
	g := testGW(t)
	setup(g, []Provider{
		{ID: "p1", BaseURL: bad.URL, Enabled: true, LimitScope: "model", RotateAccounts: true, CooldownSec: 60},
		{ID: "p2", BaseURL: good.URL, Enabled: true, LimitScope: "model", RotateAccounts: true, CooldownSec: 60},
	}, []Account{{ID: "a", Provider: "p1", Label: "A", Key: "K1", Enabled: true}, {ID: "b", Provider: "p2", Label: "B", Key: "K2", Enabled: true}},
		map[string][]string{"p1": {"deepseek-v3"}, "p2": {"qwen3-coder-480b"}})
	if w := post(g, "auto", false); w.Code != 200 {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
	g.mu.Lock()
	until := g.cool["model:a|deepseek-v3"]
	g.mu.Unlock()
	if until.Before(g.now().Add(20 * time.Minute)) {
		t.Fatalf("a model answering non-JSON must be parked for a long time, until %v", until)
	}
}

func TestPlanSizeFollowsTheProject(t *testing.T) {
	small := "# صفحة واحدة\n- زرار\n- عنوان\n"
	if c := planSizeCap(small); c < 6 || c > 12 {
		t.Fatalf("a one-page spec must get a small cap, got %d", c)
	}
	big := strings.Repeat("ميزة كبيرة بتفاصيل كتير جدا. ", 900)
	if planSizeCap(big) <= planSizeCap(small) {
		t.Fatal("a bigger spec must get a bigger cap")
	}
	if planSizeCap(strings.Repeat("x", 100000)) > planAbsoluteCap {
		t.Fatal("never above the absolute cap")
	}
}

func TestPlanCapFollowsTodaysRequests(t *testing.T) {
	setHome(t, t.TempDir())
	g := testGW(t)
	g.Mem = openTestStore(t, g.P.Root)
	spec := strings.Repeat("ميزة بتفاصيل. ", 300)
	cap0, _, known := g.planCap("p", spec)
	if known || cap0 != planSizeCap(spec) {
		t.Fatal("with no daily limit set the cap is the size cap and the headroom is unknown")
	}
	// the owner set a 50-request day for the provider and 41 are used
	os.MkdirAll(g.P.Logs(), 0o755)
	writeJSON(g.sdLimitsPath(), map[string]int{"p1": 50})
	var lines []string
	for i := 0; i < 41; i++ {
		lines = append(lines, `{"result":"ok","attempts":[{"provider":"p1"}]}`)
	}
	os.WriteFile(filepath.Join(g.P.Logs(), "gateway-"+g.now().Format("2006-01-02")+".jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	c, left, known := g.planCap("p", spec)
	if !known || left != 9 || c != 1 {
		t.Fatalf("9 requests left must allow 1 item ((9-%d)/%d), got cap %d left %d known %v", planOverhead, planReqPerItem, c, left, known)
	}
}

func TestPlanShapeRejectsChatText(t *testing.T) {
	chat := "تمام، مستني المواصفات عشان أبدأ.\n- ابعتلي الفكرة\n- وقولي التقنيات"
	if _, _, why := planShape(chat); why == "" {
		t.Fatal("chat text with two bullets must not be a plan")
	}
	if _, _, why := planShape(""); why == "" {
		t.Fatal("empty is not a plan")
	}
	if items, heads, why := planShape("# المرحلة 1\n## خطوة\n1. اعمل الهيكل\n2. اعمل الصفحة\n"); why != "" || items != 2 || heads != 2 {
		t.Fatalf("a real plan: %d %d %q", items, heads, why)
	}
}

func planGW(t *testing.T, llm LLM) (*Gateway, *Engine) {
	g, e := engGW(t, llm)
	dir := filepath.Join(g.P.Root, "projects", "pp")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "SPEC.md"), []byte("# صفحة\n- زرار\n- عنوان\n"), 0o644)
	os.WriteFile(filepath.Join(dir, ".spec-approved"), []byte(specHash([]byte("# صفحة\n- زرار\n- عنوان\n"))), 0o644)
	return g, e
}

func TestPlanGenerateRetriesChatAndImportsNothingBad(t *testing.T) {
	calls := 0
	g, _ := planGW(t, func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		calls++
		if calls == 1 {
			return "مستني المواصفات\n- ابعتلي\n- قولي", "m", nil
		}
		return "# المرحلة 1\n1. اعمل الصفحة والزرار\n2. اختبار الصفحة", "m", nil
	})
	w := call(g, "/api/plan/generate", map[string]string{"project": "pp"})
	if w.Code != 200 || calls != 2 {
		t.Fatalf("a chat reply gets one retry then a real plan: %d calls %d %s", w.Code, calls, w.Body.String())
	}
	items, _ := g.Mem.Ledger("pp")
	if len(items) != 2 {
		t.Fatalf("only the real plan is imported, got %d items", len(items))
	}
}

func TestPlanGenerateRefusesTwiceChatAndTooLong(t *testing.T) {
	g, _ := planGW(t, func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		return "مستني المواصفات", "m", nil
	})
	w := call(g, "/api/plan/generate", map[string]string{"project": "pp"})
	if w.Code != 422 {
		t.Fatalf("chat twice must be refused, got %d %s", w.Code, w.Body.String())
	}
	if items, _ := g.Mem.Ledger("pp"); len(items) != 0 {
		t.Fatal("nothing may be imported from chat text")
	}
	if _, err := os.Stat(filepath.Join(g.P.Root, "projects", "pp", "PLAN.rejected.md")); err != nil {
		t.Fatal("the rejected reply is kept for the owner")
	}
	// 40 items for a one-page project
	var long strings.Builder
	long.WriteString("# المرحلة 1\n")
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&long, "%d. نقطة رقم %d بتفاصيل\n", i, i)
	}
	g2, _ := planGW(t, func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		return long.String(), "m", nil
	})
	w = call(g2, "/api/plan/generate", map[string]string{"project": "pp"})
	if w.Code != 422 || !strings.Contains(w.Body.String(), "40") {
		t.Fatalf("a 40-item plan for one page must be refused with the count: %d %s", w.Code, w.Body.String())
	}
	if items, _ := g2.Mem.Ledger("pp"); len(items) != 0 {
		t.Fatal("an oversized plan is not imported")
	}
}

func TestPlanGenerateReportsEstimateAndCap(t *testing.T) {
	g, _ := planGW(t, func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		return "# المرحلة 1\n1. اعمل الصفحة\n2. اختبرها", "m", nil
	})
	w := call(g, "/api/plan/generate", map[string]string{"project": "pp"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"estimated_requests":6`) || !strings.Contains(w.Body.String(), `"cap"`) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestSpecGenerateSaysWhenTheTalkIsThin(t *testing.T) {
	g, _ := planGW(t, func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		return "# المواصفات\nالهدف: صفحة.\n## ناقص\n- مين المستخدمين؟\n- إيه الألوان؟", "m", nil
	})
	g.addChat("sp", "user", "صفحة واحدة")
	g.addChat("sp", "company", "تمام، مين هيستخدمها؟")
	w := call(g, "/api/spec/generate", map[string]string{"project": "sp"})
	b := w.Body.String()
	if w.Code != 200 || !strings.Contains(b, `"incomplete":true`) || !strings.Contains(b, "مين المستخدمين") || !strings.Contains(b, "gaps") {
		t.Fatalf("a thin conversation must be reported as incomplete with what is missing: %d %s", w.Code, b)
	}
}

func TestSpecGenerateNeverSavesChatAsSpec(t *testing.T) {
	g, _ := planGW(t, func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		return "مستني المواصفات", "m", nil
	})
	g.addChat("sq", "user", "عايز آلة حاسبة")
	w := call(g, "/api/spec/generate", map[string]string{"project": "sq"})
	if w.Code != 422 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(g.P.Root, "projects", "sq", "SPEC.md")); err == nil {
		t.Fatal("chat text was saved as SPEC.md")
	}
}

func TestSpecGenerateCompleteTalkIsNotIncomplete(t *testing.T) {
	g, _ := planGW(t, func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		return "# المواصفات\nالهدف: آلة حاسبة بسيطة.", "m", nil
	})
	g.addChat("sr", "user", strings.Repeat("عايز آلة حاسبة بأربع عمليات وشاشة كبيرة وزراير واضحة للمستخدم العادي. ", 3))
	w := call(g, "/api/spec/generate", map[string]string{"project": "sr"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"incomplete":false`) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

// 5: project chats are searchable, and a new message shows up without waiting for the cache.
func TestProjectChatIsSearchable(t *testing.T) {
	setHome(t, t.TempDir())
	g, _ := planGW(t, func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		return "تمام", "m", nil
	})
	if w := call(g, "/api/chat/send", map[string]string{"project": "srch", "text": "عايز نظام حجز مواعيد للعيادة"}); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	search := func(q string) string {
		r := localReq("GET", "http://127.0.0.1/api/search/chat?q="+q, nil)
		w := httptest.NewRecorder()
		g.Handler().ServeHTTP(w, r)
		return w.Body.String()
	}
	if b := search("مواعيد"); !strings.Contains(b, "project:srch") || strings.Contains(b, `"count":0`) {
		t.Fatalf("the project chat must be found: %s", b)
	}
	call(g, "/api/chat/send", map[string]string{"project": "srch", "text": "وكمان فاتورة إلكترونية"})
	if b := search("فاتورة"); !strings.Contains(b, "project:srch") {
		t.Fatalf("a message sent after the first search must be found too: %s", b)
	}
}
