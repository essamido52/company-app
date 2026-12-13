package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// z177: نقطة هدفها ملف واحد (go.mod) مش لازم تعدّي كود وبناء واختبارات.
func TestZ177ConfigOnlyItemIsNotJudgedLikeCode(t *testing.T) {
	dir := t.TempDir()
	files := []fileOut{{Path: "go.mod", Content: "module x\n"}}
	rs := []GateResult{{ID: "gofmt", Name: "تنسيق", Applicable: true, Passed: true}}
	if err := VerifyItemGates(dir, rs, files); err != nil {
		t.Fatalf("نقطة إعدادات اتقبلت مستحيل: %v", err)
	}
	bad := []GateResult{{ID: "build", Name: "go build", Applicable: true, Passed: false,
		Findings: []Finding{{Msg: "go build — exit status 1\nx.go:3: undefined: y"}}}}
	if err := VerifyItemGates(dir, bad, files); err == nil {
		t.Fatal("فحص فشل واتقبل")
	}
}

// z177: النقطة اللي بتكتب main.go مايتطلبش منها اختبارات، لأن النقطة اللي بعدها
// هي اللي بتكتبها. البناء بس هو المطلوب على مستوى النقطة.
func TestZ177CodeItemDoesNotNeedTestsYet(t *testing.T) {
	dir := t.TempDir()
	if err := writeFileForTest(dir, "go.mod", "module x\n"); err != nil {
		t.Fatal(err)
	}
	files := []fileOut{{Path: "main.go", Content: "package main\n"}}
	rs := []GateResult{
		{ID: "build", Name: "go build", Applicable: true, Passed: true},
		{ID: "tests", Name: "تشغيل الاختبارات الفعلية", Applicable: true, Passed: false,
			Findings: []Finding{{Msg: "مفيش ولا اختبار في المشروع"}}},
	}
	if err := VerifyItemGates(dir, rs, files); err != nil {
		t.Fatalf("النقطة اترفضت عشان اختبارات لسه ما اتكتبتش: %v", err)
	}
	// لكن فشل حقيقي في الاختبارات بيرفض عادي
	real := []GateResult{
		{ID: "build", Name: "go build", Applicable: true, Passed: true},
		{ID: "tests", Name: "تشغيل الاختبارات الفعلية", Applicable: true, Passed: false,
			Findings: []Finding{{Msg: "go test فشل: go test ./... — exit status 1\n--- FAIL: TestX"}}},
	}
	if err := VerifyItemGates(dir, real, files); err == nil {
		t.Fatal("اختبار فشل فعلًا واتقبل")
	}
}

// z177: الفحص النهائي بيفشل على فشل حقيقي، وبيمر لو المشروع كله ماله اختبارات
// (بيتقال كده صريح، مش بيتحول فشل).
func TestZ177FinalGatesAreStrictButSayWhenThereAreNoTests(t *testing.T) {
	dir := t.TempDir()
	noTests := []GateResult{
		{ID: "build", Name: "go build", Applicable: true, Passed: true},
		{ID: "tests", Name: "الاختبارات", Applicable: true, Passed: false,
			Findings: []Finding{{Msg: "مفيش ولا اختبار في المشروع"}}},
	}
	missing, err := VerifyFinalGates(dir, noTests, nil)
	if err != nil {
		t.Fatalf("غياب الاختبارات اتحول فشل: %v", err)
	}
	if len(missing) != 1 {
		t.Fatalf("مفيش سطر بيقول إن مفيش اختبارات: %+v", missing)
	}
	broken := []GateResult{{ID: "build", Name: "go build", Applicable: true, Passed: false,
		Findings: []Finding{{Msg: "go build — exit status 1\nx.go:3: undefined: y"}}}}
	if _, err := VerifyFinalGates(dir, broken, nil); err == nil {
		t.Fatal("بناء فاشل عدّى الفحص النهائي")
	}
}

// z177: سبب الفشل لازم يكون فيه الأمر وكود الخروج وأول ١٠ أسطر، مش نص فاضي.
func TestZ177FailTextIsNeverEmpty(t *testing.T) {
	got := failText("go test ./...", "", errors.New("exit status 1"))
	if !strings.Contains(got, "go test ./...") || !strings.Contains(got, "exit status 1") {
		t.Fatalf("الأمر أو كود الخروج مش موجود: %q", got)
	}
	if strings.Contains(got, "فشل: \n") || strings.TrimSpace(got) == "" {
		t.Fatalf("السبب فاضي: %q", got)
	}
	many := ""
	for i := 0; i < 30; i++ {
		many += "line\n"
	}
	got = failText("go test ./...", many, errors.New("exit status 2"))
	if strings.Count(got, "line") != 10 {
		t.Fatalf("مش أول ١٠ أسطر: %q", got)
	}
}

// z177: نفس الرفض مرتين ورا بعض بيوقف النقطة بسبب واضح، مش ٥ محاولات عمياء.
func TestZ177SameRejectionTwiceStopsTheItem(t *testing.T) {
	g := testGW(t)
	var calls int32
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 5, MinPass: 3,
		Gates: func(dir string) ([]GateResult, error) {
			return []GateResult{{ID: "build", Name: "go build", Applicable: true, Passed: false,
				Findings: []Finding{{Msg: "go build — exit status 1\nmain.go:2: undefined: x"}}}}, nil
		},
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			n := atomic.AddInt32(&calls, 1)
			// 191: المحتوى بيتغير كل محاولة، لأن إعادة نفس المحتوى الفاشل بقت ممنوعة
			return fmt.Sprintf("=== FILE: main.go ===\npackage main\n\n// محاولة %d\n=== END ===\n", n), "fake-model", nil
		}}
	spec := "# سبي\nخدمة صغيرة\n"
	dir := scProject(t, g, "p177", map[string]string{"SPEC.md": spec, "go.mod": "module x\n"})
	if err := writeFileForTest(dir, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p177", "# مرحلة\n1. اكتب main.go\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p177", Status: "running"}}
	e.mu.Lock()
	e.runs["p177"] = r
	e.mu.Unlock()

	if ok := e.workItem(ctx, r, "p177", dir, spec, PlanItem{Num: 1, Text: "اكتب main.go"}); ok {
		t.Fatal("النقطة اتقبلت والفحص فاشل")
	}
	if n := atomic.LoadInt32(&calls); n != 2 {
		t.Fatalf("عدد المحاولات %d، المفروض يقف عند ٢ بنفس الرفض", n)
	}
	ev, err := e.Events("p177", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, x := range ev {
		if strings.Contains(x.Text, "اتوقفت: نفس سبب الرفض اتكرر مرتين") {
			found = true
		}
	}
	if !found {
		t.Fatal("مفيش سطر بيقول ليه النقطة اتوقفت")
	}
}

// writeFileForTest writes one file under dir, creating folders as needed.
func writeFileForTest(dir, name, body string) error {
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(body), 0o644)
}
