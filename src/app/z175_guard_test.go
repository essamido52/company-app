package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// z175: panic جوه اللوب كان بيقتل العملية كلها من غير أثر. دلوقتي بيتكتب في
// data/crash.log والتشغيل بيتقفل على failed، والبرنامج يفضل شغال.
func TestZ175PanicInRunLoopIsCaughtAndRunFails(t *testing.T) {
	g := testGW(t)
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 5, MinPass: 1,
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			panic("boom in the model path")
		}}
	spec := "# سبي\nمشروع تجريبي\n"
	dir := scProject(t, g, "p175", map[string]string{"SPEC.md": spec})
	if err := os.WriteFile(filepath.Join(dir, ".spec-approved"), []byte(specHash([]byte(spec))), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p175", "# مرحلة\n1. اعمل حاجة\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p175", Status: "running"}}
	e.mu.Lock()
	e.runs["p175"] = r
	e.mu.Unlock()

	e.loopSafe(ctx, r, "p175", spec) // must come back, not take the process with it

	if st := e.State("p175"); st.Status != "failed" {
		t.Fatalf("التشغيل ما اتقفلش على failed: %+v", st)
	}
	raw, err := os.ReadFile(filepath.Join(g.P.Data(), "crash.log"))
	if err != nil {
		t.Fatalf("مفيش crash.log: %v", err)
	}
	if !strings.Contains(string(raw), "engine-loop") || !strings.Contains(string(raw), "boom in the model path") {
		t.Fatalf("الخطأ مش مكتوب في crash.log: %s", string(raw))
	}
}

// z175: نداء HTTP بيـpanic كان بيقطع الاتصال بالسكوت. دلوقتي بيرجع 500 ورسالة.
func TestZ175PanickingHandlerAnswers500AndLogs(t *testing.T) {
	g := testGW(t)
	h := g.recoverHTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom in a handler")
	}))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", "/api/run/state?project=p", nil))
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("الرد مش 500: %d", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "خطأ داخلي") {
		t.Fatalf("مفيش رسالة للمستخدم: %s", rr.Body.String())
	}
	raw, _ := os.ReadFile(filepath.Join(g.P.Data(), "crash.log"))
	if !strings.Contains(string(raw), "/api/run/state") {
		t.Fatalf("الخطأ مش مكتوب: %s", string(raw))
	}
}

// z175: النبضة بتتكتب كل فترة وفيها الـpid وحالة كل تشغيل.
func TestZ175HeartbeatHasPIDAndRunState(t *testing.T) {
	g := testGW(t)
	scProject(t, g, "hb", map[string]string{"SPEC.md": "# سبي\n"})
	e := g.engine()
	e.mu.Lock()
	e.runs["hb"] = &Run{st: RunState{Project: "hb", Status: "running", Item: 1, Text: "بنكتب الملفات"}}
	e.mu.Unlock()

	stop := g.startHeartbeat(20 * time.Millisecond)
	time.Sleep(90 * time.Millisecond)
	stop()

	raw, err := os.ReadFile(g.beatPath())
	if err != nil {
		t.Fatalf("مفيش ملف نبضة: %v", err)
	}
	var b Beat
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatalf("النبضة مش JSON: %v %s", err, string(raw))
	}
	if b.PID != os.Getpid() {
		t.Fatalf("الـpid غلط: %d", b.PID)
	}
	if b.Runs["hb"] != "running" {
		t.Fatalf("حالة التشغيل مش في النبضة: %+v", b.Runs)
	}
	trail, err := os.ReadFile(g.beatLog())
	if err != nil || len(strings.Split(strings.TrimSpace(string(trail)), "\n")) < 1 {
		t.Fatalf("مفيش سطر في سجل النبضة: %v %q", err, string(trail))
	}
}

// z175: قاعدة بيانات مقفولة لازم تكون 503 مفهوم، مش مصفوفة فاضية تتقري كأن مفيش أثر.
func TestZ175EventsWithClosedStoreIsAnErrorNotSilence(t *testing.T) {
	g := testGW(t)
	// 176: القفل لازم يتقفل قبل ما نشيل المرجع. لو شلناه من غير Close، sqlite بيفضل
	// ماسك app.db وويندوز مش بيعرف يمسح مجلد التست بعد كده.
	if g.Mem != nil && g.Mem.DB != nil {
		if err := g.Mem.DB.Close(); err != nil {
			t.Fatalf("قفل المتجر فشل: %v", err)
		}
		// دليل إن المقبض اتقفل فعلًا، مش بس إننا شلنا المرجع
		if err := g.Mem.DB.Ping(); err == nil {
			t.Fatal("المتجر لسه مفتوح بعد Close")
		}
	}
	g.Mem.DB = nil
	t.Cleanup(func() {
		if g.Mem != nil {
			_ = g.Mem.Close() // لا يضر لو اتقفل: nil-safe، ومقصود إن الترتيب يبقى واضح
		}
	})
	rr := httptest.NewRecorder()
	g.runEventsJSON(rr, "p", 0)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("الرد مش 503: %d %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "مش مفتوحة") {
		t.Fatalf("مفيش سبب مفهوم: %s", rr.Body.String())
	}
}
