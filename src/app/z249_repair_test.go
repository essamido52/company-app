package app

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// z249: تشخيص وضع الإصلاح. أهم شرط عند مو: لو المشروع سليم، الرسالة تقول
// «المشروع سليم أصلًا» وصفر نداءات موديل. التستات دي بتفشل لو أي نداء موديل حصل.

// z249Engine: جيت واي حقيقي بمحرك، ومسار موديل بيفشل التست لو اتلمس.
func z249Engine(t *testing.T) (*Gateway, string) {
	t.Helper()
	g := testGW(t)
	project := "z249probe"
	dir := filepath.Join(g.P.Root, "projects", project)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	e := g.engine()
	e.realLLM = false
	e.llm = func(_ context.Context, model, proj string, msgs []Msg) (string, string, error) {
		t.Fatalf("التشخيص نادى الموديل (%s/%s) — المفروض صفر نداءات", model, proj)
		return "", "", nil
	}
	return g, project
}

func z249Diagnose(t *testing.T, g *Gateway, project string) RepairDiagnosis {
	t.Helper()
	rec := httptest.NewRecorder()
	body := strings.NewReader(`{"project":"` + project + `"}`)
	g.Handler().ServeHTTP(rec, localReq("POST", "http://127.0.0.1/api/repair/diagnose", body))
	if rec.Code != 200 {
		t.Fatalf("التشخيص رجع %d: %s", rec.Code, rec.Body.String())
	}
	var d RepairDiagnosis
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatalf("رد غير مفهوم: %s", rec.Body.String())
	}
	return d
}

// (١) كله أخضر: «المشروع سليم أصلًا»، وصفر نداءات موديل، وصفر محاولات.
func TestZ249HealthyProjectSaysSoWithZeroModelCalls(t *testing.T) {
	g, project := z249Engine(t)
	g.engine().Gates = func(string) ([]GateResult, error) {
		return []GateResult{
			{ID: "build", Name: "بناء الكود وفحص الصياغة", Applicable: true, Passed: true},
			{ID: "tests", Name: "تشغيل الاختبارات الفعلية", Applicable: true, Passed: true},
			{ID: "vuln", Name: "فحص الثغرات", Applicable: false}, // مش بينطبق: مش داخل الحساب
		}, nil
	}
	d := z249Diagnose(t, g, project)
	if d.Status != "healthy" {
		t.Fatalf("مشروع كله أخضر ماتقالش سليم: %+v", d)
	}
	if !strings.Contains(d.Message, "المشروع سليم أصلًا") {
		t.Fatalf("الرسالة مش بتقول إن المشروع سليم: %q", d.Message)
	}
	if d.ModelCalls != 0 {
		t.Fatalf("التشخيص حسب نداءات موديل: %d", d.ModelCalls)
	}
	if d.Ran != 2 || len(d.Red) != 0 || len(d.Unknown) != 0 {
		t.Fatalf("حساب الفحوصات غلط: %+v", d)
	}
	if d.MaxAttempts != RepairMaxAttempts {
		t.Fatalf("سقف المحاولات مش متعرّف: %d", d.MaxAttempts)
	}
}

// (٢) فيه فحص أحمر: بيتسمّى، وسببه بيتقال، ومابيتقالش إنه نجح.
func TestZ249RedProjectNamesTheCheckAndItsReason(t *testing.T) {
	g, project := z249Engine(t)
	g.engine().Gates = func(string) ([]GateResult, error) {
		return []GateResult{
			{ID: "build", Name: "بناء الكود وفحص الصياغة", Applicable: true, Passed: true},
			{ID: "tests", Name: "تشغيل الاختبارات الفعلية", Applicable: true, Passed: false,
				Findings: []Finding{{Msg: "go test فشل: go test ./... — exit status 1\n--- FAIL: TestSum"}}},
		}, nil
	}
	d := z249Diagnose(t, g, project)
	if d.Status != "red" {
		t.Fatalf("فحص فاشل ماتحسبش أحمر: %+v", d)
	}
	if len(d.Red) != 1 || d.Red[0].ID != "tests" {
		t.Fatalf("الفحص الأحمر مش متسمّى: %+v", d.Red)
	}
	if !strings.Contains(d.Red[0].Why, "TestSum") || !strings.Contains(d.Red[0].Why, "exit status 1") {
		t.Fatalf("سبب الفحص الأحمر ناقص: %q", d.Red[0].Why)
	}
	if !strings.Contains(d.Message, "تشغيل الاختبارات الفعلية") {
		t.Fatalf("الرسالة مش بتسمّي الفحص الأحمر: %q", d.Message)
	}
	if strings.Contains(d.Message, "سليم") {
		t.Fatalf("الرسالة بتقول سليم وفيه فحص أحمر: %q", d.Message)
	}
}

// (٣) فحص ماشتغلش: مش «سليم»، ومش «فشل» — «مش قادر أتأكد».
func TestZ249CheckThatDidNotRunIsNeverCalledHealthy(t *testing.T) {
	g, project := z249Engine(t)
	g.engine().Gates = func(string) ([]GateResult, error) {
		return []GateResult{
			{ID: "build", Name: "بناء الكود وفحص الصياغة", Applicable: true, Passed: true},
			{ID: "lint", Name: "فحص الأسلوب", Applicable: true, Unverified: true, Why: "golangci-lint مش منصب"},
		}, nil
	}
	d := z249Diagnose(t, g, project)
	if d.Status != "unknown" {
		t.Fatalf("فحص ماشتغلش اتحسب %q: %+v", d.Status, d)
	}
	if strings.Contains(d.Message, "سليم أصلًا") {
		t.Fatalf("ادعى إن المشروع سليم وفحص ماشتغلش: %q", d.Message)
	}
	if len(d.Unknown) != 1 || !strings.Contains(d.Unknown[0].Why, "golangci-lint") {
		t.Fatalf("الفحص اللي ماشتغلش مش متسمّى بسببه: %+v", d.Unknown)
	}
	if len(d.Red) != 0 {
		t.Fatalf("فحص ماشتغلش اتحسب أحمر: %+v", d.Red)
	}
}

// (٤) على مشروع حقيقي على القرص: الفحوصات بتشتغل فعلًا (مش محاكاة)، ومفيش موديل.
func TestZ249DiagnosisRunsTheRealGatesOnDisk(t *testing.T) {
	g, project := z249Engine(t)
	dir := filepath.Join(g.P.Root, "projects", project)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module z249probe\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc Sum(a, b int) int { return a + b }\n\nfunc main() { _ = Sum(1, 2) }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main_test.go"), []byte("package main\n\nimport \"testing\"\n\nfunc TestSum(t *testing.T) {\n\tif Sum(1, 2) != 3 {\n\t\tt.Fatal(\"sum\")\n\t}\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d := z249Diagnose(t, g, project)
	if d.Ran == 0 {
		t.Fatalf("مفيش ولا فحص اشتغل على مشروع حقيقي: %+v", d)
	}
	if d.Status != "healthy" && d.Status != "red" && d.Status != "unknown" {
		t.Fatalf("حالة غير معروفة: %q", d.Status)
	}
	t.Logf("REAL DIAGNOSIS: status=%s ran=%d red=%v unknown=%v\n%s", d.Status, d.Ran, d.Red, d.Unknown, d.Message)
}

// (٥) مشروع مش موجود: خطأ مفهوم، مش تشخيص وهمي.
func TestZ249MissingProjectIsAnErrorNotAVerdict(t *testing.T) {
	g, _ := z249Engine(t)
	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, localReq("POST", "http://127.0.0.1/api/repair/diagnose", strings.NewReader(`{"project":"ghost-z249"}`)))
	if rec.Code != 400 {
		t.Fatalf("مشروع مش موجود رجع %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "مش موجود") {
		t.Fatalf("الخطأ مش مفهوم: %s", rec.Body.String())
	}
}

// (٦) نص العدّاد ونص السقف: اللي مو طلبه بالحرف.
func TestZ249AttemptLineAndCapMessageNameTheRedCheck(t *testing.T) {
	if got := repairAttemptLine(2); got != "محاولة ٢ من ٦" {
		t.Fatalf("سطر العدّاد غلط: %q", got)
	}
	if got := repairAttemptLine(RepairMaxAttempts); got != "محاولة ٦ من ٦" {
		t.Fatalf("آخر محاولة غلط: %q", got)
	}
	d := RepairDiagnosis{Status: "red", Red: []RepairCheck{
		{ID: "tests", Name: "تشغيل الاختبارات الفعلية", Why: "go test فشل: go test ./... — exit status 1\n--- FAIL: TestSum"},
	}}
	msg := repairCapMessage(d)
	t.Logf("REAL CAP MESSAGE:\n%s", msg)
	if !strings.Contains(msg, "٦") {
		t.Fatalf("السقف مش مذكور: %q", msg)
	}
	if !strings.Contains(msg, "تشغيل الاختبارات الفعلية") || !strings.Contains(msg, "exit status 1") {
		t.Fatalf("الفحص الأحمر أو سببه مش مذكور: %q", msg)
	}
	if strings.Contains(msg, "\n--- FAIL") {
		t.Fatalf("السبب طلع بأسطر كتير بدل سطر واحد: %q", msg)
	}
	if got := repairCapMessage(RepairDiagnosis{Status: "unknown", Unknown: []RepairCheck{{ID: "lint", Name: "فحص الأسلوب"}}}); !strings.Contains(got, "فحص الأسلوب") {
		t.Fatalf("الفحص غير المتحقق مش مذكور: %q", got)
	}
}

// (٧) z251: الحلقة بتوقف من غير أي نداء موديل لو المشروع سليم.
func TestZ251HealthyProjectStartsNoRepairLoopAndCallsNoModel(t *testing.T) {
	g, project := z249Engine(t)
	g.engine().Gates = func(string) ([]GateResult, error) {
		return []GateResult{{ID: "build", Name: "بناء الكود وفحص الصياغة", Applicable: true, Passed: true}}, nil
	}
	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, localReq("POST", "http://127.0.0.1/api/repair/start", strings.NewReader(`{"project":"`+project+`"}`)))
	if rec.Code != 200 {
		t.Fatalf("البدء رجع %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Started   bool            `json:"started"`
		Diagnosis RepairDiagnosis `json:"diagnosis"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Started || out.Diagnosis.Status != "healthy" {
		t.Fatalf("مشروع سليم بدأ حلقة إصلاح: %+v", out)
	}
	if !strings.Contains(out.Diagnosis.Message, "سليم أصلًا") {
		t.Fatalf("الرسالة مش بتقول سليم: %q", out.Diagnosis.Message)
	}
}

// (٨) z251: مشروع باظ والموديل بيصلحه من أول محاولة: محاولة واحدة بس، والعدّاد ظاهر.
func TestZ251RepairLoopFixesOnFirstAttempt(t *testing.T) {
	g, project := z249Engine(t)
	dir := filepath.Join(g.P.Root, "projects", project)
	broken := "package main\n\nfunc main() { \n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module z251probe\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	// تست موجود من الأول: المصلح بيمسك البناء البايظ، مش بيلمس الاختبار.
	if err := os.WriteFile(filepath.Join(dir, "main_test.go"), []byte("package main\n\nimport \"testing\"\n\nfunc TestSum(t *testing.T) {\n\tif Sum(1, 2) != 3 {\n\t\tt.Fatal(\"sum\")\n\t}\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := g.engine()
	calls := 0
	e.llm = func(_ context.Context, model, proj string, msgs []Msg) (string, string, error) {
		calls++
		return "=== FILE: main.go ===\npackage main\n\nfunc Sum(a, b int) int { return a + b }\n\nfunc main() { _ = Sum(1, 2) }\n=== END ===\n", "m", nil
	}
	if _, err := e.StartRepair(project); err != nil {
		t.Fatalf("الحلقة ماتبدأتش: %v", err)
	}
	waitRunDone(t, e, project, 60*time.Second)
	if calls != 1 {
		t.Fatalf("عدد نداءات الموديل %d، والمتوقع محاولة واحدة", calls)
	}
	ev := repairEvents(t, e, project)
	if !strings.Contains(ev, "محاولة ١ من ٦") {
		t.Fatalf("العدّاد مش ظاهر في السجل:\n%s", ev)
	}
	if !strings.Contains(ev, "المشروع بقى سليم بعد المحاولة ١ من ٦") {
		t.Fatalf("رسالة النجاح مش موجودة:\n%s", ev)
	}
}

// (٩) z251: مشروع باظ والموديل مش بيصلّح: ٦ محاولات بالظبط، والسقف بيسمّي الفحص وسببه.
func TestZ251RepairLoopStopsAtTheCapAndNamesTheRedCheck(t *testing.T) {
	g, project := z249Engine(t)
	dir := filepath.Join(g.P.Root, "projects", project)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module z251probe2\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() { \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := g.engine()
	calls := 0
	e.llm = func(_ context.Context, model, proj string, msgs []Msg) (string, string, error) {
		calls++
		return "=== FILE: main.go ===\npackage main\n\nfunc main() { \n=== END ===\n", "m", nil
	}
	if _, err := e.StartRepair(project); err != nil {
		t.Fatalf("الحلقة ماتبدأتش: %v", err)
	}
	waitRunDone(t, e, project, 120*time.Second)
	if calls != RepairMaxAttempts {
		t.Fatalf("عدد المحاولات %d، والسقف %d", calls, RepairMaxAttempts)
	}
	ev := repairEvents(t, e, project)
	t.Logf("REAL EVENTS TAIL:\n%s", tailOf(ev, 12))
	if !strings.Contains(ev, "محاولة ٦ من ٦") {
		t.Fatalf("آخر محاولة مش ظاهرة:\n%s", ev)
	}
	if !strings.Contains(ev, "وقفت عند ٦ محاولات والفحص لسه أحمر") {
		t.Fatalf("رسالة السقف مش موجودة:\n%s", ev)
	}
	if !strings.Contains(ev, "بناء الكود وفحص الصياغة") {
		t.Fatalf("الفحص الأحمر مش متسمّى في رسالة السقف:\n%s", ev)
	}
}

func waitRunDone(t *testing.T, e *Engine, project string, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		st := e.State(project).Status
		if st == "done" || st == "failed" || st == "stopped" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("الحلقة ماخلصتش في الوقت (%s)", d)
}

func repairEvents(t *testing.T, e *Engine, project string) string {
	t.Helper()
	var b strings.Builder
	evs, err := e.Events(project, 0, 1000)
	if err != nil {
		t.Fatalf("السجل مش مقروء: %v", err)
	}
	for _, ev := range evs {
		b.WriteString(ev.Text + "\n")
	}
	return b.String()
}
