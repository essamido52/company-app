package app

// z134: three defects the red-team run on z133 exposed.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sixItems = `# المرحلة 1
## خطوة 1
1. دالة Add في calc.go مع اختبار
2. دالة Sub في calc.go مع اختبار
3. دالة Mul في calc.go مع اختبار
4. دالة Div في calc.go مع اختبار
5. دالة Mod في calc.go مع اختبار
6. دالة Pow في calc.go مع اختبار
`

// z134 (1): سطر التقرير النهائي بيطلع من اللي اتسجل فعلًا، وسطر واحد بس.
func TestZ134FinalReportComesFromWhatWasRecorded(t *testing.T) {
	g, e := engGW(t, buildLLM(nil))
	if _, _, _, err := g.Mem.ImportPlan("rep", sixItems); err != nil {
		t.Fatal(err)
	}
	var n int
	g.Mem.DB.QueryRow(`SELECT count(*) FROM plan_items WHERE project='rep'`).Scan(&n)
	if n != 6 {
		t.Fatalf("الخطة اتقرت %d نقط مش 6", n)
	}
	for _, num := range []int{1, 2, 4, 6} {
		if err := g.Mem.Accept("rep", num, []string{"build", "lint", "tests"}, 3); err != nil {
			t.Fatalf("قبول النقطة %d: %v", num, err)
		}
	}
	for _, num := range []int{3, 5} {
		if _, err := g.Mem.DB.Exec(`UPDATE plan_items SET status='failed' WHERE project='rep' AND num=?`, num); err != nil {
			t.Fatal(err)
		}
	}
	got := e.finalReport("rep")
	if !strings.Contains(got, "4 نقطة عدّت") || !strings.Contains(got, "2 فشلت") {
		t.Fatalf("التقرير مش مطابق للمسجل (4 عدّت و2 فشلت): %q", got)
	}
	if strings.Contains(got, "كل النقط") {
		t.Fatalf("سطرين متناقضين في تقرير واحد: %q", got)
	}
	if !strings.Contains(got, "3)") || !strings.Contains(got, "5)") {
		t.Fatalf("التقرير مش بيقول اللي فشل: %q", got)
	}

	// ومفيش فشل: سطر واحد بيقول كله عدّى، وبعدد النقط
	if _, _, _, err := g.Mem.ImportPlan("clean", "# المرحلة 1\n## خطوة 1\n1. دالة Add\n2. دالة Sub\n"); err != nil {
		t.Fatal(err)
	}
	for _, num := range []int{1, 2} {
		if err := g.Mem.Accept("clean", num, []string{"build", "lint", "tests"}, 3); err != nil {
			t.Fatal(err)
		}
	}
	if got := e.finalReport("clean"); !strings.Contains(got, "كل النقط (2) عدّت") {
		t.Fatalf("تقرير النجاح: %q", got)
	}
}

// z134 (2): المراجع بيشوف المشروع كله زي ما هو على الديسك، مش بس ملفات آخر رد.
func TestZ134ReviewerSeesTheWholeProject(t *testing.T) {
	var reviewerPrompt string
	base := buildLLM(nil)
	llm := func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		if len(msgs) > 1 && strings.Contains(msgs[0].Content, "مراجع مستقل") {
			reviewerPrompt = msgs[1].Content
		}
		return base(ctx, model, project, msgs)
	}
	g, e := engGW(t, llm)
	setupProject(t, g, "rev")
	dir := g.projectDir("rev")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// ملف موجود في المشروع وعمره ما رجع في رد الباني
	pkg := `{"name":"rev","port":8080}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(pkg), 0o644); err != nil {
		t.Fatal(err)
	}
	call(g, "/api/spec/approve", map[string]string{"project": "rev"})
	if w := call(g, "/api/plan/generate", map[string]string{"project": "rev"}); w.Code != 200 {
		t.Fatalf("plan %d %s", w.Code, w.Body)
	}
	if err := e.Start("rev"); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, "rev", "done", "blocked")
	if reviewerPrompt == "" {
		t.Fatal("المراجع ماتناداش أصلًا")
	}
	if !strings.Contains(reviewerPrompt, "config.json") {
		t.Fatalf("المراجع مش شايف كل ملفات المشروع (config.json مش في الطلب)")
	}
	if !strings.Contains(reviewerPrompt, "ملفات المشروع الحالية") {
		t.Fatal("المراجع مأخدش قايمة ملفات المشروع")
	}
	if !strings.Contains(reviewerPrompt, "الفحوصات اللي البرنامج نفسه شغّلها") {
		t.Fatal("المراجع مش عارف إن الفحوصات بتتنفذ بالبرنامج")
	}
}

// z134 (3): الفاصل بيتطبق على نفس الدالة اللي المحرك بيناديها (chatLLM)، ومابيتحسبش على مدة النداء.
func TestZ134EnginePathWaitsTheGap(t *testing.T) {
	g, _, hits := pollSetup(t, okPoll)
	oldGap := pollMinGap
	pollMinGap = 2 * time.Second
	t.Cleanup(func() { pollMinGap = oldGap })
	// pollSetup بيسجل الساعة الوهمية، فبنرجع النوم الحقيقي هنا: الفحص لازم يقيس وقت حقيقي
	oldSleep := pollSleep
	pollSleep = func(ctx context.Context, d time.Duration) error { time.Sleep(d); return nil }
	t.Cleanup(func() { pollSleep = oldSleep })
	if _, _, err := g.chatLLM(context.Background(), "auto", "calc", []Msg{{"user", "hi"}}); err != nil {
		t.Fatalf("أول نداء: %v", err)
	}
	start := time.Now()
	if _, _, err := g.chatLLM(context.Background(), "auto", "calc", []Msg{{"user", "hi"}}); err != nil {
		t.Fatalf("تاني نداء: %v", err)
	}
	elapsed := time.Since(start)
	if elapsed < 1900*time.Millisecond {
		t.Fatalf("التاني ماشتغلش يستنى الفاصل: %v (نداءات %d)", elapsed, *hits)
	}
	trs := g.readTraces(5)
	found := false
	for _, tr := range trs {
		for _, sp := range tr.Spans {
			if sp.Name == "poll_wait" && sp.Ms >= 1900 {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("مفيش poll_wait في ترايس المسار اللي المحرك بيستخدمه")
	}
}

// z134 (3): فاصل الموديل المجاني بيبان في الترايس لوحده، مش محسوب على مدة النداء.
func TestZ134TheGapIsItsOwnSpan(t *testing.T) {
	g, _, _ := pollSetup(t, okPoll)
	for i := 0; i < 2; i++ {
		b, _ := json.Marshal(map[string]any{
			"model":    pollProviderID + "|" + pollModel,
			"messages": []any{map[string]any{"role": "user", "content": "hi"}},
		})
		r := localReq("POST", "http://127.0.0.1/v1/chat/completions", bytes.NewReader(b))
		r.Header.Set("X-Project", "calc")
		w := httptest.NewRecorder()
		g.Proxy(w, r)
		if w.Code != 200 {
			t.Fatalf("النداء %d: %d %s", i+1, w.Code, w.Body.String())
		}
	}
	trs := g.readTraces(5)
	if len(trs) < 2 {
		t.Fatalf("الترايسات: %d", len(trs))
	}
	// الأحدث الأول: التاني هو اللي فيه انتظار
	var wait, attempt *TraceSpan
	for i := range trs[0].Spans {
		switch trs[0].Spans[i].Name {
		case "poll_wait":
			wait = &trs[0].Spans[i]
		case "attempt":
			attempt = &trs[0].Spans[i]
		}
	}
	if wait == nil {
		t.Fatal("مفيش span اسمه poll_wait: الفاصل لسه بيتحسب جوه مدة النداء")
	}
	if wait.Ms < 45000 {
		t.Fatalf("الانتظار المسجل %d ms أقل من 45 ثانية", wait.Ms)
	}
	if attempt == nil {
		t.Fatal("مفيش span للنداء")
	}
	if attempt.Ms > 2000 {
		t.Fatalf("مدة النداء المسجلة %d ms فيها انتظار: لازم تكون مدة النداء الحقيقية بس", attempt.Ms)
	}
	if attempt.Start <= wait.Start {
		t.Fatalf("النداء بدأ قبل الانتظار: attempt=%s wait=%s", attempt.Start, wait.Start)
	}
}
