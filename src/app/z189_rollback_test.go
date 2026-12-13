package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// z189: الرجوع بعد محاولة فاشلة بيغيّر الملف، والبصمة لازم تتحدث معاه، وإلا المحاولة
// اللي بعدها تقرا كتابة البرنامج كأنها تغيير من بره.
func TestZ189RollbackDoesNotLookLikeAnOutsideChange(t *testing.T) {
	g := testGW(t)
	var n int32
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 3, MinPass: 1,
		Gates: func(dir string) ([]GateResult, error) {
			if atomic.LoadInt32(&n) < 2 { // أول محاولتين بيفشلوا
				return []GateResult{{ID: "build", Name: "go build", Applicable: true, Passed: false,
					Findings: []Finding{{Msg: fmt.Sprintf("سبب مختلف %d", atomic.LoadInt32(&n))}}}}, nil
			}
			return []GateResult{{ID: "build", Name: "go build", Applicable: true, Passed: true}}, nil
		},
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			if strings.Contains(msgs[0].Content, "مراجع مستقل") {
				return "VERDICT: PASS", "reviewer", nil
			}
			k := atomic.AddInt32(&n, 1)
			return fmt.Sprintf("=== FILE: healthservice/main_test.go ===\npackage main\n\n// محاولة %d\nfunc TestX(t *testing.T) { if 1 == == 2 {} }\n=== END ===\n", k), "fake-model", nil
		}}
	spec := "# سبي\nخدمة\n"
	// الملف موجود قبل النقطة (زي ما كتبته نقطة سابقة): الرجوع بيرجّعه، مش بيشيله.
	dir := scProject(t, g, "p189", map[string]string{
		"SPEC.md":                    spec,
		"healthservice/go.mod":       "module healthservice\n\ngo 1.21\n",
		"healthservice/main_test.go": "package main\n\nimport \"testing\"\n\nfunc TestOK(t *testing.T) {}\n",
	})
	if err := writeFileForTest(dir, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p189", "# مرحلة\n1. اكتب main_test.go\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p189", Status: "running"}}
	e.mu.Lock()
	e.runs["p189"] = r
	e.mu.Unlock()

	if ok := e.workItem(ctx, r, "p189", dir, spec, PlanItem{Num: 1, Text: "اكتب main_test.go"}); !ok {
		ev, _ := e.Events("p189", 0, 300)
		for _, x := range ev {
			t.Logf("EV %s %s", x.Kind, x.Text)
		}
		t.Fatal("النقطة فشلت رغم إن الرجوع والكتابة من البرنامج نفسه")
	}
	ev, _ := e.Events("p189", 0, 300)
	for _, x := range ev {
		if strings.Contains(x.Text, "اتغير من بره") || strings.Contains(x.Text, "اتعمل من بره") {
			t.Fatalf("الحارس قرا الرجوع كتغيير من بره: %s", x.Text)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "healthservice", "main_test.go")); err != nil {
		t.Fatalf("الملف مش موجود بعد القبول: %v", err)
	}
}
