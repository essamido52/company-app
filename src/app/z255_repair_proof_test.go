package app

// z255: إثبات إيجابي كامل لحلقة الإصلاح بمزوّد **حتمي** (fake): مشروع Go بايظ
// متعمد، المزوّد بيرجّع الملف المصحّح بالظبط، والحلقة بتشتغل من StartRepair لحد
// الآخر. الشرط: الفحص الأحمر الحقيقي نفسه هو اللي بيقلب أخضر — بنعيد تشغيل
// RunGates على القرص بعد الكتابة، من برّه الحلقة، ومش بناخد كلام الحلقة على عماه.
//
// ده إثبات بمزوّد حتمي، **مش** إثبات بموديل حقيقي. الموديل الحقيقي محتاج مفاتيح.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const z255BrokenMain = "package main\n\nfunc main() { \n"

const z255FixedMain = "package main\n\nfunc Sum(a, b int) int { return a + b }\n\nfunc main() { _ = Sum(1, 2) }\n"

const z255TestFile = "package main\n\nimport \"testing\"\n\nfunc TestSum(t *testing.T) {\n\tif Sum(1, 2) != 3 {\n\t\tt.Fatal(\"sum\")\n\t}\n}\n"

// z255Project: مشروع Go حقيقي على القرص: ملف بايظ + تست سليم.
func z255Project(t *testing.T, g *Gateway, name, mainSrc string) string {
	t.Helper()
	dir := filepath.Join(g.P.Root, "projects", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module "+name+"\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main_test.go"), []byte(z255TestFile), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// z255Gate: نتيجة فحص واحد من تشغيل حقيقي على القرص.
func z255Gate(t *testing.T, dir, id string) GateResult {
	t.Helper()
	rs, err := RunGates(dir)
	if err != nil {
		t.Fatalf("الفحوصات ماتشغلتش: %v", err)
	}
	for _, r := range rs {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("مفيش فحص بالاسم %q", id)
	return GateResult{}
}

// z255Files: محتوى الملفات اللي في المشروع، عشان نعرف إيه اللي اتغيّر بالظبط.
func z255Files(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = string(b)
	}
	return out
}

func TestZ255RepairLoopTurnsTheRealRedGateGreen(t *testing.T) {
	g, project := z249Engine(t) // مسار الموديل بيفشّل التست لو اتلمس قبل ما نستبدله
	dir := z255Project(t, g, project, z255BrokenMain)

	// (١) قبل أي حاجة: الفحص الأحمر حقيقي، مش ادعاء.
	before := z255Gate(t, dir, "build")
	if before.Passed || !before.Applicable {
		t.Fatalf("المشروع المفروض يبقى بايظ والفحص أحمر، وطلع: %+v", before)
	}
	beforeFiles := z255Files(t, dir)
	diag, err := g.engine().DiagnoseRepair(project)
	if err != nil {
		t.Fatal(err)
	}
	if diag.Status != "red" || len(diag.Red) == 0 {
		t.Fatalf("التشخيص ماقالش إن فيه أحمر: %+v", diag)
	}
	t.Logf("BEFORE: status=%s red=%d أول سبب: %s", diag.Status, len(diag.Red), firstLine(diag.Red[0].Why))

	// (٢) المزوّد الحتمي: نفس الملف المصحّح كل مرة، ومن غير أي شبكة.
	e := g.engine()
	calls := 0
	e.llm = func(_ context.Context, model, proj string, msgs []Msg) (string, string, error) {
		calls++
		return "=== FILE: main.go ===\n" + z255FixedMain + "=== END ===\n", "fake-deterministic", nil
	}

	// (٣) الحلقة كاملة من StartRepair.
	start, err := e.StartRepair(project)
	if err != nil {
		t.Fatalf("الحلقة ماتبدأتش: %v", err)
	}
	if start.Status != "red" {
		t.Fatalf("البداية مكانتش على فحص أحمر: %+v", start)
	}
	waitRunDone(t, e, project, 120*time.Second)

	// (٤) بعد الحلقة: الفحص الأحمر الحقيقي على القرص بقى أخضر — من برّه الحلقة.
	after := z255Gate(t, dir, "build")
	if !after.Passed {
		t.Fatalf("الفحص لسه أحمر بعد الإصلاح: %+v", after)
	}
	afterDiag, err := e.DiagnoseRepair(project)
	if err != nil {
		t.Fatal(err)
	}
	if afterDiag.Status != "healthy" {
		t.Fatalf("التشخيص بعد الإصلاح مش سليم: %+v", afterDiag)
	}

	// (٥) الملف اللي على القرص هو المصحّح فعلًا، ومفيش حاجة تانية اتلمست.
	afterFiles := z255Files(t, dir)
	if got := afterFiles["main.go"]; got != z255FixedMain {
		t.Fatalf("محتوى main.go على القرص مش المصحّح:\n%q", got)
	}
	var changed []string
	for name, body := range afterFiles {
		if beforeFiles[name] != body {
			changed = append(changed, name)
		}
	}
	if len(changed) != 1 || changed[0] != "main.go" {
		t.Fatalf("الملفات اللي اتغيّرت مش المتوقع: %v", changed)
	}
	if beforeFiles["main_test.go"] != afterFiles["main_test.go"] {
		t.Fatal("التست الموجود اتلمس، والمفروض مايتلمسش")
	}

	// (٦) العدد والحالة النهائية.
	if calls != 1 {
		t.Fatalf("عدد نداءات المزوّد %d، والمتوقع محاولة واحدة", calls)
	}
	ev := repairEvents(t, e, project)
	t.Logf("CHANGED FILES: %v | ATTEMPTS(calls)=%d | state=%s", changed, calls, e.State(project).Status)
	t.Logf("REAL EVENTS:\n%s", tailOf(ev, 8))
	if !strings.Contains(ev, "محاولة ١ من ٦") {
		t.Fatalf("العدّاد مش في السجل:\n%s", ev)
	}
	if !strings.Contains(ev, "المشروع بقى سليم بعد المحاولة ١ من ٦") {
		t.Fatalf("رسالة النجاح مش في السجل:\n%s", ev)
	}
	if st := e.State(project).Status; st != "done" {
		t.Fatalf("حالة التشغيل بعد النجاح %q، والمتوقع done", st)
	}
}

// z255: الحالة السلبية جنبه: مشروع سليم = صفر نداءات وصفر حلقة.
func TestZ255HealthyProjectNeedsNoModelAtAll(t *testing.T) {
	g, project := z249Engine(t)
	dir := z255Project(t, g, project, z255FixedMain)

	if r := z255Gate(t, dir, "build"); !r.Passed {
		t.Fatalf("المشروع المفروض سليم: %+v", r)
	}
	e := g.engine()
	calls := 0
	e.llm = func(_ context.Context, model, proj string, msgs []Msg) (string, string, error) {
		calls++
		return "", "", nil
	}
	d, err := e.StartRepair(project)
	if err != nil {
		t.Fatalf("مشروع سليم رجّع خطأ: %v", err)
	}
	if d.Status != "healthy" || !strings.Contains(d.Message, "سليم أصلًا") {
		t.Fatalf("مشروع سليم ماتقالش سليم: %+v", d)
	}
	time.Sleep(150 * time.Millisecond) // فرصة لأي goroutine كانت هتبدأ
	if calls != 0 {
		t.Fatalf("مشروع سليم اتنادى عليه الموديل %d مرة", calls)
	}
	if st := e.State(project).Status; st == "running" {
		t.Fatalf("مشروع سليم بدأ حلقة: %q", st)
	}
}
