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

// z183: الملف اللي من غير مجلد بيتكتب جوه مجلد البناء، مش في جذر المشروع.
func TestZ183FilesLandInTheBuildFolder(t *testing.T) {
	g := testGW(t)
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 2, MinPass: 1,
		Gates: func(dir string) ([]GateResult, error) {
			return []GateResult{{ID: "build", Name: "go build", Applicable: true, Passed: true}}, nil
		},
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			if strings.Contains(msgs[0].Content, "مراجع مستقل") {
				return "VERDICT: PASS", "reviewer", nil
			}
			return "=== FILE: main.go ===\npackage main\n\nfunc main() {}\n=== END ===\n", "fake-model", nil
		}}
	spec := "# سبي\nخدمة\n"
	dir := scProject(t, g, "p183", map[string]string{
		"SPEC.md":                 spec,
		"healthservice/go.mod":    "module healthservice\n\ngo 1.21\n",
		"healthservice/main_x.go": "package main\n",
	})
	if err := writeFileForTest(dir, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p183", "# مرحلة\n1. اكتب main.go\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p183", Status: "running"}}
	e.mu.Lock()
	e.runs["p183"] = r
	e.mu.Unlock()
	if ok := e.workItem(ctx, r, "p183", dir, spec, PlanItem{Num: 1, Text: "اكتب main.go"}); !ok {
		t.Fatal("النقطة اترفضت")
	}
	if _, err := os.Stat(filepath.Join(dir, "healthservice", "main.go")); err != nil {
		t.Fatalf("الملف مش جوه مجلد البناء: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "main.go")); err == nil {
		t.Fatal("الملف اتكتب في جذر المشروع كمان")
	}
	ev, _ := e.Events("p183", 0, 200)
	shown := false
	for _, x := range ev {
		if strings.Contains(x.Text, "كتب: healthservice/main.go") && strings.Contains(x.Text, "المصدر:") {
			shown = true
		}
	}
	if !shown {
		t.Fatal("سطر الكتابة مش بيقول المكان الحقيقي")
	}
}

// z183: ملف كتبته محاولة فاشلة بيتشال، فمابيكسرش النقط اللي بعده.
func TestZ183FailedAttemptRollsBackItsFiles(t *testing.T) {
	g := testGW(t)
	var n int32
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 2, MinPass: 1,
		Gates: func(dir string) ([]GateResult, error) {
			return []GateResult{{ID: "build", Name: "go build", Applicable: true, Passed: false,
				Findings: []Finding{{Msg: fmt.Sprintf("سبب %d", atomic.LoadInt32(&n))}}}}, nil
		},
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			atomic.AddInt32(&n, 1)
			return "=== FILE: main_test.go ===\npackage main\n\nfunc TestX(t *testing.T) { if 1 == == 2 {} }\n=== END ===\n", "fake-model", nil
		}}
	spec := "# سبي\nخدمة\n"
	dir := scProject(t, g, "p183b", map[string]string{
		"SPEC.md":              spec,
		"healthservice/go.mod": "module healthservice\n\ngo 1.21\n",
	})
	if err := writeFileForTest(dir, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p183b", "# مرحلة\n1. اكتب main_test.go\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p183b", Status: "running"}}
	e.mu.Lock()
	e.runs["p183b"] = r
	e.mu.Unlock()
	if ok := e.workItem(ctx, r, "p183b", dir, spec, PlanItem{Num: 1, Text: "اكتب main_test.go"}); ok {
		t.Fatal("النقطة اتقبلت والفحص فاشل")
	}
	if _, err := os.Stat(filepath.Join(dir, "healthservice", "main_test.go")); err == nil {
		t.Fatal("الملف البايظ فضل في المشروع بعد ما النقطة فشلت")
	}
}
