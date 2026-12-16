package app

// z261: «حارس» — خدمة محلية بتراقب مشروع، ولو فحص حقيقي بقى أحمر بتشغّل نفس حلقة
// الإصلاح، وبتكتب تقرير على القرص. التستات دي بتشتغل بمزوّد حتمي (fake)، مش بموديل
// حقيقي — الإثبات ده إثبات الحارس، مش إثبات موديل.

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

// z261Guard: حارس على جيت واي حقيقي.
func z261Guard(t *testing.T) (*Gateway, *Guard, string) {
	t.Helper()
	g := testGW(t)
	gu := g.guard()
	if gu == nil {
		t.Fatal("الحارس مش موجود")
	}
	return g, gu, ""
}

// (١) مشروع باظ → الحارس لقطه، صلّحه، وكتب تقرير.
func TestZ261GuardCatchesABrokenProjectAndRepairsIt(t *testing.T) {
	g, gu, _ := z261Guard(t)
	project := "z261broken"
	dir := z255Project(t, g, project, z255BrokenMain)

	// قبل: أحمر حقيقي.
	if r := z255Gate(t, dir, "build"); r.Passed {
		t.Fatalf("المشروع المفروض يبقى بايظ: %+v", r)
	}

	e := g.engine()
	calls := 0
	e.llm = func(_ context.Context, model, proj string, msgs []Msg) (string, string, error) {
		calls++
		return "=== FILE: main.go ===\n" + z255FixedMain + "=== END ===\n", "fake-deterministic", nil
	}
	gu.mu.Lock()
	gu.projs = []string{project}
	gu.mu.Unlock()
	gu.tick()

	if r := z255Gate(t, dir, "build"); !r.Passed {
		t.Fatalf("الفحص الحقيقي لسه أحمر بعد الحارس: %+v", r)
	}
	if calls != 1 {
		t.Fatalf("عدد نداءات المزوّد %d، والمتوقع محاولة واحدة", calls)
	}
	// التقرير: سطر JSONL + ملخص بالعربي.
	day := time.Now().Format("2006-01-02")
	raw, err := os.ReadFile(filepath.Join(g.P.Data(), "guard", "report-"+day+".jsonl"))
	if err != nil {
		t.Fatalf("التقرير مش مكتوب: %v", err)
	}
	var entry GuardEntry
	if err := json.Unmarshal([]byte(strings.TrimSpace(strings.Split(string(raw), "\n")[0])), &entry); err != nil {
		t.Fatalf("سطر التقرير مش JSON صالح: %v\n%s", err, raw)
	}
	if entry.Before != "red" || entry.After != "healthy" || !entry.Repaired || entry.Attempts != 1 {
		t.Fatalf("التقرير مش بيوصف اللي حصل: %+v", entry)
	}
	if len(entry.Changed) != 1 || entry.Changed[0] != "main.go" {
		t.Fatalf("الملفات اللي اتغيّرت مش مكتوبة صح: %v", entry.Changed)
	}
	md, err := os.ReadFile(filepath.Join(g.P.Data(), "guard", "latest.md"))
	if err != nil {
		t.Fatalf("الملخص مش مكتوب: %v", err)
	}
	t.Logf("REPORT MD:\n%s", string(md))
	if !strings.Contains(string(md), "اتصلح في ١ محاولة") {
		t.Fatalf("الملخص مش بيقول إنه اتصلح: %s", md)
	}
}

// (٢) مشروع سليم → صفر نداءات وصفر كتابة في المشروع.
func TestZ261GuardLeavesAHealthyProjectAlone(t *testing.T) {
	g, gu, _ := z261Guard(t)
	project := "z261healthy"
	dir := z255Project(t, g, project, z255FixedMain)
	before := z255Files(t, dir)

	e := g.engine()
	calls := 0
	e.llm = func(_ context.Context, model, proj string, msgs []Msg) (string, string, error) {
		calls++
		return "", "", nil
	}
	gu.mu.Lock()
	gu.projs = []string{project}
	gu.mu.Unlock()
	gu.tick()

	if calls != 0 {
		t.Fatalf("مشروع سليم اتنادى عليه الموديل %d مرة", calls)
	}
	after := z255Files(t, dir)
	for name, body := range after {
		if before[name] != body {
			t.Fatalf("الحارس عدّل ملف في مشروع سليم: %s", name)
		}
	}
	st := gu.Status()
	p, ok := st.Last[project]
	if !ok || p.Status != "healthy" || p.Repaired {
		t.Fatalf("حالة المشروع بعد الدورة غلط: %+v", p)
	}
	if !strings.Contains(p.Message, "سليم") {
		t.Fatalf("الرسالة مش بتقول سليم: %q", p.Message)
	}
}

// (٣) مفيش موديل متاح: الحارس بيقول إنه محتاج موديل، ومابيدّعيش إصلاح.
func TestZ261GuardWithoutAModelSaysSoAndClaimsNothing(t *testing.T) {
	g, gu, _ := z261Guard(t)
	project := "z261nomodel"
	dir := z255Project(t, g, project, z255BrokenMain)

	e := g.engine()
	e.llm = func(_ context.Context, model, proj string, msgs []Msg) (string, string, error) {
		return "", "", errText("مفيش مزوّد متاح")
	}
	gu.mu.Lock()
	gu.projs = []string{project}
	gu.mu.Unlock()
	gu.tick()

	if r := z255Gate(t, dir, "build"); r.Passed {
		t.Fatalf("المشروع اتصلح من غير موديل: %+v", r)
	}
	st := gu.Status()
	p := st.Last[project]
	if p.Repaired {
		t.Fatalf("الحارس ادّعى إصلاح من غير موديل: %+v", p)
	}
	if p.Status != "red" {
		t.Fatalf("الحالة المفروض تفضل حمرا: %+v", p)
	}
	if !strings.Contains(p.Message, "فضل أحمر") {
		t.Fatalf("الرسالة مش بتقول إنه فضل أحمر: %q", p.Message)
	}
}

// (٤) بدء/إيقاف من المسارات: الحالة بتتغيّر فعلًا.
func TestZ261GuardStartsAndStops(t *testing.T) {
	g := testGW(t)
	project := "z261start"
	_ = z255Project(t, g, project, z255FixedMain)
	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, localReq("POST", "http://127.0.0.1/api/guard/start", strings.NewReader(`{"project":"`+project+`","every_minutes":60}`)))
	w := rec
	if w.Code != 200 {
		t.Fatalf("البدء رجع %d: %s", w.Code, w.Body.String())
	}
	st := g.guard().Status()
	if !st.Running {
		t.Fatalf("الحارس مش شغال بعد البدء: %+v", st)
	}
	rec = httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, localReq("POST", "http://127.0.0.1/api/guard/stop", nil))
	w = rec
	if w.Code != 200 {
		t.Fatalf("الإيقاف رجع %d: %s", w.Code, w.Body.String())
	}
	if g.guard().Status().Running {
		t.Fatal("الحارس لسه شغال بعد الإيقاف")
	}
}

// (٥) الحارس بيراقب المشاريع اللي اتحددت بس — مشروع تاني في نفس المجلد مايتلمسش.
func TestZ261GuardWatchesOnlyTheProjectsItWasGiven(t *testing.T) {
	g, gu, _ := z261Guard(t)
	watched := "z261watched"
	other := "z261other"
	z255Project(t, g, watched, z255BrokenMain)
	otherDir := z255Project(t, g, other, z255BrokenMain)
	otherBefore := z255Files(t, otherDir)

	e := g.engine()
	e.llm = func(_ context.Context, model, proj string, msgs []Msg) (string, string, error) {
		return "=== FILE: main.go ===\n" + z255FixedMain + "=== END ===\n", "fake", nil
	}
	gu.mu.Lock()
	gu.projs = []string{watched}
	gu.mu.Unlock()
	gu.tick()

	// المشروع المراقب اتصلح
	if r := z255Gate(t, filepath.Join(g.P.Root, "projects", watched), "build"); !r.Passed {
		t.Fatalf("المشروع المراقب لسه بايظ: %+v", r)
	}
	// والتاني زي ما هو بالحرف
	otherAfter := z255Files(t, otherDir)
	for name, body := range otherAfter {
		if otherBefore[name] != body {
			t.Fatalf("الحارس لمس مشروع مش بتاعه: %s", name)
		}
	}
	if _, ok := gu.Status().Last[other]; ok {
		t.Fatal("الحارس سجّل مشروع مش مراقب")
	}
}

// (٦) السليم وغير المتحقق: بيتسجلوا، ومايتلمسوش (سنابشوت قبل/بعد متطابق).
func TestZ261GuardRecordsHealthyAndUnknownWithoutTouchingThem(t *testing.T) {
	g, gu, _ := z261Guard(t)
	healthy := "z261h"
	unknown := "z261u"
	hDir := z255Project(t, g, healthy, z255FixedMain)
	uDir := filepath.Join(g.P.Root, "projects", unknown)
	if err := os.MkdirAll(uDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uDir, "notes.txt"), []byte("مشروع لسه من غير كود"), 0o644); err != nil {
		t.Fatal(err)
	}
	hBefore, uBefore := z255Files(t, hDir), z255Files(t, uDir)

	e := g.engine()
	calls := 0
	e.llm = func(_ context.Context, model, proj string, msgs []Msg) (string, string, error) {
		calls++
		return "", "", nil
	}
	gu.mu.Lock()
	gu.projs = []string{healthy, unknown}
	gu.mu.Unlock()
	gu.tick()

	if calls != 0 {
		t.Fatalf("نداءات موديل على مشاريع سليمة/غير متحققة: %d", calls)
	}
	for name, body := range z255Files(t, hDir) {
		if hBefore[name] != body {
			t.Fatalf("الحارس عدّل مشروع سليم: %s", name)
		}
	}
	for name, body := range z255Files(t, uDir) {
		if uBefore[name] != body {
			t.Fatalf("الحارس عدّل مشروع غير متحقق: %s", name)
		}
	}
	st := gu.Status()
	if st.Last[healthy].Status != "healthy" || st.Last[unknown].Status != "unknown" {
		t.Fatalf("الحالتين مش مسجلين صح: %+v", st.Last)
	}
	if !strings.Contains(st.Last[unknown].Message, "مش قادر أتأكد") {
		t.Fatalf("رسالة غير المتحقق مش واضحة: %q", st.Last[unknown].Message)
	}
}

// (٧) الإصلاح اللي فشل: تقرير واضح — كان أحمر، فضل أحمر، عدد المحاولات، والفحص اللي لسه أحمر وسببه.
func TestZ261FailedRepairLeavesAClearReport(t *testing.T) {
	g, gu, _ := z261Guard(t)
	project := "z261stillred"
	dir := z255Project(t, g, project, z255BrokenMain)

	e := g.engine()
	calls := 0
	e.llm = func(_ context.Context, model, proj string, msgs []Msg) (string, string, error) {
		calls++
		return "=== FILE: main.go ===\n" + z255BrokenMain + "=== END ===\n", "fake-same", nil
	}
	gu.mu.Lock()
	gu.projs = []string{project}
	gu.mu.Unlock()
	gu.tick()

	if calls != RepairMaxAttempts {
		t.Fatalf("عدد المحاولات %d، والسقف %d", calls, RepairMaxAttempts)
	}
	if r := z255Gate(t, dir, "build"); r.Passed {
		t.Fatal("المشروع المفروض يفضل بايظ")
	}
	day := time.Now().Format("2006-01-02")
	raw, err := os.ReadFile(filepath.Join(g.P.Data(), "guard", "report-"+day+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var entry GuardEntry
	if err := json.Unmarshal([]byte(strings.TrimSpace(strings.Split(string(raw), "\n")[0])), &entry); err != nil {
		t.Fatalf("سطر التقرير مش JSON: %v", err)
	}
	t.Logf("FAILED REPORT: %+v", entry)
	if entry.Before != "red" || entry.After != "red" || entry.Repaired {
		t.Fatalf("التقرير مش بيقول إنه فضل أحمر: %+v", entry)
	}
	if entry.Attempts != RepairMaxAttempts {
		t.Fatalf("عدد المحاولات في التقرير %d", entry.Attempts)
	}
	if len(entry.Red) == 0 || entry.Red[0].Name == "" || entry.Red[0].Why == "" {
		t.Fatalf("الفحص اللي لسه أحمر أو سببه مش مكتوب: %+v", entry.Red)
	}
	md, _ := os.ReadFile(filepath.Join(g.P.Data(), "guard", "latest.md"))
	if !strings.Contains(string(md), "فضل أحمر") {
		t.Fatalf("الملخص مش بيقول إنه فضل أحمر: %s", md)
	}
}

// (٨) الإيقاف بيوقف فعلًا: بعد stop مفيش دورات جديدة ولا سطور جديدة في التقرير.
func TestZ261StopReallyStopsTicking(t *testing.T) {
	g := testGW(t)
	project := "z261stopped"
	_ = z255Project(t, g, project, z255FixedMain)
	gu := g.guard()
	if err := gu.Start([]string{project}, 40*time.Millisecond); err != nil {
		t.Fatalf("البدء فشل: %v", err)
	}
	time.Sleep(160 * time.Millisecond) // كذا دورة
	gu.Stop()
	reportPath := filepath.Join(g.P.Data(), "guard", "report-"+time.Now().Format("2006-01-02")+".jsonl")
	linesAfterStop := z261CountLines(t, reportPath)
	ticks := gu.Status().Ticks
	time.Sleep(300 * time.Millisecond) // أطول من الفاصل بكتير
	if got := z261CountLines(t, reportPath); got != linesAfterStop {
		t.Fatalf("التقرير كبر بعد الإيقاف: %d سطر، وبقى %d", linesAfterStop, got)
	}
	if st := gu.Status(); st.Ticks != ticks || st.Running {
		t.Fatalf("الحارس لسه بيدور بعد الإيقاف: ticks %d->%d running=%v", ticks, st.Ticks, st.Running)
	}
}

func z261CountLines(t *testing.T, path string) int {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) != "" {
			n++
		}
	}
	return n
}
