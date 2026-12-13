package app

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// z184: المسار مايتضمّش على مجلد البناء مرتين.
func TestZ184PathIsNotPrefixedTwice(t *testing.T) {
	dir := t.TempDir()
	bdir := dir + "/healthservice"
	cases := map[string]string{
		"main.go":                             "healthservice/main.go",
		"healthservice/main.go":               "healthservice/main.go",
		"healthservice/healthservice/main.go": "healthservice/main.go",
		"healthservice/healthservice/healthservice/main_test.go": "healthservice/main_test.go",
	}
	for in, want := range cases {
		_, relProj, relBuild, err := writeTarget(dir, bdir, in)
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if relProj != want {
			t.Fatalf("%s → %s، المفروض %s", in, relProj, want)
		}
		if strings.Contains(relProj, "healthservice/healthservice") {
			t.Fatalf("لسه متكرر: %s", relProj)
		}
		if relBuild != strings.TrimPrefix(want, "healthservice/") {
			t.Fatalf("مسار مجلد البناء غلط لـ%s: %s", in, relBuild)
		}
	}
	// مشروع في الجذر: مفيش إضافة
	_, relProj, _, err := writeTarget(dir, dir, "main.go")
	if err != nil || relProj != "main.go" {
		t.Fatalf("مشروع في الجذر اتغير مساره: %q %v", relProj, err)
	}
}

// z184: الحارس مايوقفش المحاولة اللي بعدها على كتابة البرنامج نفسه.
func TestZ184TheProgramsOwnWriteIsNotAConflict(t *testing.T) {
	g := testGW(t)
	var n int32
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 3, MinPass: 1,
		Gates: func(dir string) ([]GateResult, error) {
			if k := atomic.LoadInt32(&n); k < 3 {
				return []GateResult{{ID: "build", Name: "go build", Applicable: true, Passed: false,
					Findings: []Finding{{Msg: fmt.Sprintf("سبب مختلف رقم %d", k)}}}}, nil
			}
			return []GateResult{{ID: "build", Name: "go build", Applicable: true, Passed: true}}, nil
		},
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			atomic.AddInt32(&n, 1)
			if strings.Contains(msgs[0].Content, "مراجع مستقل") {
				return "VERDICT: PASS", "reviewer", nil
			}
			n := atomic.AddInt32(&n, 1)
			return fmt.Sprintf("=== FILE: healthservice/main.go ===\npackage main\n\nfunc main() {} // محاولة %d\n=== END ===\n", n), "fake-model", nil
		}}
	spec := "# سبي\nخدمة\n"
	dir := scProject(t, g, "p184", map[string]string{
		"SPEC.md":              spec,
		"healthservice/go.mod": "module healthservice\n\ngo 1.21\n",
	})
	if err := writeFileForTest(dir, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p184", "# مرحلة\n1. اكتب main.go\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p184", Status: "running"}}
	e.mu.Lock()
	e.runs["p184"] = r
	e.mu.Unlock()
	if ok := e.workItem(ctx, r, "p184", dir, spec, PlanItem{Num: 1, Text: "اكتب main.go"}); !ok {
		t.Fatal("النقطة فشلت رغم إن كل محاولة كتبت نفس الملف")
	}
	ev, _ := e.Events("p184", 0, 300)
	for _, x := range ev {
		if strings.Contains(x.Text, "اتغير من بره") || strings.Contains(x.Text, "اتعمل من بره") {
			t.Fatalf("الحارس وقف على كتابة البرنامج نفسه: %s", x.Text)
		}
		if strings.Contains(x.Text, "healthservice/healthservice") {
			t.Fatalf("مسار متداخل في اللوج: %s", x.Text)
		}
	}
}
