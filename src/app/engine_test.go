package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const goMod = "=== FILE: go.mod ===\nmodule x\n\ngo 1.22\n=== END ===\n"
const goodCode = goMod + "=== FILE: calc.go ===\npackage x\n\n// Add returns a+b.\nfunc Add(a, b int) int {\n\treturn a + b\n}\n=== END ===\n=== FILE: calc_test.go ===\npackage x\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(2, 3) != 5 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n=== END ===\n"
const todoCode = goMod + "=== FILE: calc.go ===\npackage x\n\nfunc Add(a, b int) int {\n\t// TODO implement\n\treturn 0\n}\n=== END ===\n"

func engGW(t *testing.T, llm LLM) (*Gateway, *Engine) {
	g := testGW(t)
	m := openTestStore(t, g.P.Root)
	g.Mem = m
	e := g.engine()
	e.llm = llm
	e.realLLM = false
	e.Retry = 20 * time.Millisecond
	return g, e
}

func call(g *Gateway, path string, body any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	r := localReq("POST", "http://127.0.0.1"+path, bytes.NewReader(b))
	// the app's own page carries the per-process owner token
	r.Header.Set("X-Owner-Token", g.ownerToken)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	return w
}

func waitStatus(t *testing.T, e *Engine, p string, want ...string) RunState {
	t.Helper()
	// a run builds, runs the gates (go build, vet, test) and reviews; on a loaded
	// Windows runner that takes far longer than on a laptop, so wait on a deadline
	// and say what the run was doing when it ran out
	deadline := time.Now().Add(120 * time.Second)
	for time.Now().Before(deadline) {
		s := e.State(p)
		for _, w := range want {
			if s.Status == w {
				return s
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	evs, _ := e.Events(p, 0, 400)
	for i := len(evs) - 1; i >= 0 && i >= len(evs)-15; i-- {
		t.Logf("last event: %s %s %s", evs[i].Kind, evs[i].Role, evs[i].Text)
	}
	t.Fatalf("status never reached %v within 120s, last %+v", want, e.State(p))
	return RunState{}
}

func setupProject(t *testing.T, g *Gateway, p string) {
	if w := call(g, "/api/chat/send", map[string]string{"project": p, "text": "عايز آلة حاسبة"}); w.Code != 200 {
		t.Fatalf("chat %d %s", w.Code, w.Body)
	}
	if w := call(g, "/api/spec/generate", map[string]string{"project": p}); w.Code != 200 {
		t.Fatalf("spec %d %s", w.Code, w.Body)
	}
}

func TestFullFlowWithRetriesReviewAndLessons(t *testing.T) {
	var builds, reviews int32
	llm := func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		sys := msgs[0].Content
		switch {
		case strings.Contains(sys, "فريق استقبال"):
			return "فهمت. المقاسات؟", "m1", nil
		case strings.Contains(sys, "مواصفات مكتوبة"):
			return "# مواصفات\nدالة Add تجمع رقمين.", "m1", nil
		case strings.Contains(sys, "خطة تنفيذ"):
			return "# المرحلة 1\n## خطوة 1\n1. دالة Add في calc.go مع اختبار: Add(2,3)=5\n", "m1", nil
		case strings.Contains(sys, "مراجع مستقل"):
			if atomic.AddInt32(&reviews, 1) == 1 {
				return "VERDICT: FAIL\ncalc.go: لازم حالة سالبة", "m2", nil
			}
			return "VERDICT: PASS", "m2", nil
		default:
			if atomic.AddInt32(&builds, 1) == 1 {
				return todoCode, "m1", nil
			}
			return goodCode, "m1", nil
		}
	}
	g, e := engGW(t, llm)
	setupProject(t, g, "calc")
	// start is refused until the spec is approved
	if w := call(g, "/api/plan/generate", map[string]string{"project": "calc"}); w.Code != 400 {
		t.Fatalf("plan allowed without approval: %d", w.Code)
	}
	if err := e.Start("calc"); err == nil {
		t.Fatal("start allowed without approved spec")
	}
	call(g, "/api/spec/approve", map[string]string{"project": "calc"})
	if w := call(g, "/api/plan/generate", map[string]string{"project": "calc"}); w.Code != 200 {
		t.Fatalf("plan %d %s", w.Code, w.Body)
	}
	if err := e.Start("calc"); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, "calc", "done", "blocked")
	if s := e.State("calc"); s.Status != "done" {
		evs, _ := e.Events("calc", 0, 100)
		for _, ev := range evs {
			t.Log(ev.Kind, ev.Role, ev.Text)
		}
		t.Fatalf("state %+v", s)
	}
	items, _ := g.Mem.Ledger("calc")
	if len(items) != 1 || items[0].Status != "accepted" || len(strings.Split(items[0].Gates, ",")) < 3 {
		t.Fatalf("ledger %+v", items)
	}
	if builds != 3 || reviews != 2 {
		t.Fatalf("builds %d reviews %d (want 3 and 2: TODO rejected by gate, then review fail, then pass)", builds, reviews)
	}
	ls, _ := g.Mem.Lessons(10)
	if len(ls) == 0 {
		t.Fatal("a fixed mistake must become a lesson")
	}
	evs, _ := e.Events("calc", 0, 200)
	kinds := map[string]bool{}
	for _, ev := range evs {
		kinds[ev.Kind] = true
	}
	for _, k := range []string{"step", "write", "gate", "review", "error", "done"} {
		if !kinds[k] {
			t.Errorf("no %s event", k)
		}
	}
	if _, err := os.Stat(filepath.Join(g.P.Root, "projects", "calc", "calc.go")); err != nil {
		t.Fatal("file not written")
	}
	if cp, _ := g.Mem.LatestCheckpoint("calc"); cp == nil {
		t.Fatal("no checkpoint")
	}
}

func TestWaitsWhenNoModelsThenContinues(t *testing.T) {
	var n int32
	llm := func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		sys := msgs[0].Content
		if strings.Contains(sys, "مراجع مستقل") {
			return "VERDICT: PASS", "m", nil
		}
		if atomic.AddInt32(&n, 1) <= 3 {
			return "", "", errNoModels
		}
		return goodCode, "m", nil
	}
	g, e := engGW(t, llm)
	dir := filepath.Join(g.P.Root, "projects", "w")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "SPEC.md"), []byte("spec"), 0o644)
	os.WriteFile(filepath.Join(dir, ".spec-approved"), []byte(specHash([]byte("spec"))), 0o644)
	g.Mem.ImportPlan("w", "# p\n1. اعمل Add\n")
	e.Start("w")
	// the gates run go build/vet/test, so on a loaded Windows runner the run takes far longer
	// than 4s: wait on a deadline. The waiting state lasts only a few ms (Retry is 20ms), so a
	// poll can miss it; the run's own "limit" events are the record that it waited.
	deadline := time.Now().Add(120 * time.Second)
	for e.State("w").Status != "done" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if e.State("w").Status != "done" {
		t.Fatalf("state %+v", e.State("w"))
	}
	limits := 0
	levs, _ := e.Events("w", 0, 200)
	for _, ev := range levs {
		if ev.Kind == "limit" {
			limits++
		}
	}
	if limits < 3 {
		t.Fatalf("the run must have waited 3 times (model had no limits left), limit events: %d", limits)
	}
	evs, _ := e.Events("w", 0, 50)
	found := false
	for _, ev := range evs {
		if ev.Kind == "limit" {
			found = true
		}
	}
	if !found {
		t.Fatal("limit event missing")
	}
}

func TestBlocksAfterMaxTriesAndStopWorks(t *testing.T) {
	llm := func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		return todoCode, "m", nil // always fails the gates
	}
	g, e := engGW(t, llm)
	e.MaxTry = 3
	dir := filepath.Join(g.P.Root, "projects", "b")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "SPEC.md"), []byte("s"), 0o644)
	os.WriteFile(filepath.Join(dir, ".spec-approved"), []byte(specHash([]byte("s"))), 0o644)
	g.Mem.ImportPlan("b", "# p\n1. حاجة\n")
	e.Start("b")
	// z131: العقد الجديد — التشغيل مابيقفش على نقطة فاشلة، بيخلص والتقرير بيقولها
	s := waitStatus(t, e, "b", "done")
	if s.Item != 1 {
		t.Fatalf("%+v", s)
	}
	items, _ := g.Mem.Ledger("b")
	if items[0].Status == "accepted" {
		t.Fatal("failing work must never be accepted")
	}
	if items[0].Status != "failed" {
		t.Fatalf("النقطة الفاشلة لازم تتسجل failed، طلعت %q", items[0].Status)
	}
	// stop on a long wait
	g2, e2 := engGW(t, func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		return "", "", errNoModels
	})
	e2.Retry = time.Hour
	d2 := filepath.Join(g2.P.Root, "projects", "s")
	os.MkdirAll(d2, 0o755)
	os.WriteFile(filepath.Join(d2, "SPEC.md"), []byte("s"), 0o644)
	os.WriteFile(filepath.Join(d2, ".spec-approved"), []byte(specHash([]byte("s"))), 0o644)
	g2.Mem.ImportPlan("s", "# p\n1. x\n")
	e2.Start("s")
	waitStatus(t, e2, "s", "waiting")
	call(g2, "/api/run/stopall", map[string]string{})
	waitStatus(t, e2, "s", "stopped")
}

func TestEditAppendsItemAndPreviewInjectsPicker(t *testing.T) {
	g, _ := engGW(t, nil)
	g.Mem.ImportPlan("pv", "# p\n1. a\n")
	w := call(g, "/api/edit", map[string]string{"project": "pv", "text": "خليه أخضر", "target": "button#buy"})
	if w.Code != 200 {
		t.Fatal(w.Body)
	}
	items, _ := g.Mem.Ledger("pv")
	if len(items) != 2 || !strings.Contains(items[1].Text, "button#buy") {
		t.Fatalf("%+v", items)
	}
	dir := filepath.Join(g.P.Root, "projects", "pv")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html><body><button id=buy>x</button></body></html>"), 0o644)
	os.WriteFile(filepath.Join(dir, ".spec-approved"), []byte("secret"), 0o644)
	r := localReq("GET", "http://127.0.0.1/preview/pv/", nil)
	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, r)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "postMessage") || !strings.Contains(rec.Body.String(), "<button id=buy>") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	for _, bad := range []string{"/preview/pv/.spec-approved", "/preview/pv/../../config/accounts.enc", "/preview/..%2f/x"} {
		r = localReq("GET", "http://127.0.0.1"+bad, nil)
		rec = httptest.NewRecorder()
		g.Handler().ServeHTTP(rec, r)
		if rec.Code == 200 {
			t.Fatalf("%s served", bad)
		}
	}
}

func TestStartEmitsStartEvent(t *testing.T) {
	llm := func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		sys := msgs[0].Content
		switch {
		case strings.Contains(sys, "فريق استقبال"):
			return "تمام", "m1", nil
		case strings.Contains(sys, "مواصفات مكتوبة"):
			return "# مواصفات\nدالة Add.", "m1", nil
		case strings.Contains(sys, "خطة تنفيذ"):
			return "# المرحلة 1\n## خطوة 1\n1. دالة Add في calc.go مع اختبار\n", "m1", nil
		case strings.Contains(sys, "مراجع مستقل"):
			return "VERDICT: PASS", "m2", nil
		default:
			return goodCode, "m1", nil
		}
	}
	g, e := engGW(t, llm)
	setupProject(t, g, "evcalc")
	call(g, "/api/spec/approve", map[string]string{"project": "evcalc"})
	if w := call(g, "/api/plan/generate", map[string]string{"project": "evcalc"}); w.Code != 200 {
		t.Fatalf("plan %d %s", w.Code, w.Body)
	}
	if err := e.Start("evcalc"); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, "evcalc", "done", "blocked")
	evs, err := e.Events("evcalc", 0, 10)
	if err != nil || len(evs) == 0 {
		t.Fatalf("events: %v %v", err, evs)
	}
	if evs[0].Kind != "start" {
		t.Fatalf("the first persisted event must mark the real run start, got %q", evs[0].Kind)
	}
}
