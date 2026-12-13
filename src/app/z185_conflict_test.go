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

// z185: ملف كتبه البرنامج في نقطة، والنقطة اللي بعدها مابتعتبرهوش «اتغير من بره»،
// حتى لو gofmt غيّر شكله بعد الكتابة.
func TestZ185TheNextItemDoesNotSeeOurOwnWriteAsAConflict(t *testing.T) {
	g := testGW(t)
	var fails int32
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 3, MinPass: 1,
		Gates: func(dir string) ([]GateResult, error) {
			if atomic.LoadInt32(&fails) < 2 { // أول نقطتين بيفشلوا بأسباب مختلفة
				return []GateResult{{ID: "build", Name: "go build", Applicable: true, Passed: false,
					Findings: []Finding{{Msg: fmt.Sprintf("سبب %d", atomic.LoadInt32(&fails))}}}}, nil
			}
			return []GateResult{{ID: "build", Name: "go build", Applicable: true, Passed: true}}, nil
		},
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			if strings.Contains(msgs[0].Content, "مراجع مستقل") {
				return "VERDICT: PASS", "reviewer", nil
			}
			n := atomic.AddInt32(&fails, 1)
			return fmt.Sprintf("=== FILE: healthservice/main.go ===\npackage main\n\nfunc main()   {\n\tx:=1\n\t_=x\n\t_=%d\n}\n=== END ===\n", n), "fake-model", nil
		}}
	spec := "# سبي\nخدمة\n"
	dir := scProject(t, g, "p185", map[string]string{
		"SPEC.md":              spec,
		"healthservice/go.mod": "module healthservice\n\ngo 1.21\n",
	})
	if err := writeFileForTest(dir, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p185", "# مرحلتين\n1. اكتب main.go\n2. حسّن main.go\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p185", Status: "running"}}
	e.mu.Lock()
	e.runs["p185"] = r
	e.mu.Unlock()

	// النقطة 1: تلات محاولات، كل واحدة بتكتب نفس الملف (وبتتنسق بـgofmt)
	if ok := e.workItem(ctx, r, "p185", dir, spec, PlanItem{Num: 1, Text: "اكتب main.go"}); !ok {
		t.Fatal("النقطة 1 فشلت")
	}
	// النقطة 2: لازم تكتب فوق نفس الملف من غير حارس تعارض
	if ok := e.workItem(ctx, r, "p185", dir, spec, PlanItem{Num: 2, Text: "حسّن main.go"}); !ok {
		t.Fatal("النقطة 2 فشلت")
	}
	ev, _ := e.Events("p185", 0, 400)
	for _, x := range ev {
		if strings.Contains(x.Text, "اتغير من بره") || strings.Contains(x.Text, "اتعمل من بره") {
			t.Fatalf("الحارس وقف على كتابة البرنامج نفسه: %s", x.Text)
		}
	}
}

// z185: التغيير الحقيقي من بره لسه بيوقف الكتابة.
func TestZ185ARealOutsideChangeStillStopsTheWrite(t *testing.T) {
	g := testGW(t)
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 2, MinPass: 1,
		Gates: func(dir string) ([]GateResult, error) {
			return []GateResult{{ID: "build", Name: "go build", Applicable: true, Passed: false,
				Findings: []Finding{{Msg: "مش مظبوط"}}}}, nil
		},
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			return "=== FILE: main.go ===\npackage main\n\nfunc main() { _ = 1 }\n=== END ===\n", "fake-model", nil
		}}
	spec := "# سبي\nخدمة\n"
	dir := scProject(t, g, "p185b", map[string]string{"SPEC.md": spec, "go.mod": "module x\n", "main.go": "package main\n"})
	if err := writeFileForTest(dir, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p185b", "# مرحلة\n1. اكتب main.go\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p185b", Status: "running"}}
	e.mu.Lock()
	e.runs["p185b"] = r
	e.mu.Unlock()
	// لقطة الشغل بتتاخد في أول نداء، وبعدها بنغيّر الملف من بره
	e.baseMu.Lock()
	if e.runBase == nil {
		e.runBase = map[string]map[string]string{}
	}
	e.runBase["p185b"] = conflictSnapshot(dir)
	e.baseMu.Unlock()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\n// تغيير من بره\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.workItem(ctx, r, "p185b", dir, spec, PlanItem{Num: 1, Text: "اكتب main.go"})
	ev, _ := e.Events("p185b", 0, 200)
	found := false
	for _, x := range ev {
		if strings.Contains(x.Text, "اتغير من بره") {
			found = true
		}
	}
	if !found {
		t.Fatal("التغيير من بره مابقاش بيتوقف")
	}
}

// z185: لو كل الملفات اترفضت، سطر «كتب:» بيقول السبب بدل ما يطلع فاضي.
func TestZ185RejectedWritesAreNotAnEmptyLine(t *testing.T) {
	g := testGW(t)
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 2, MinPass: 1,
		Gates: func(dir string) ([]GateResult, error) { return []GateResult{}, nil },
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			return "=== FILE: ../evil.go ===\npackage main\n=== END ===\n", "fake-model", nil
		}}
	spec := "# سبي\nخدمة\n"
	dir := scProject(t, g, "p185c", map[string]string{"SPEC.md": spec, "go.mod": "module x\n"})
	if err := writeFileForTest(dir, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p185c", "# مرحلة\n1. اكتب main.go\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p185c", Status: "running"}}
	e.mu.Lock()
	e.runs["p185c"] = r
	e.mu.Unlock()
	e.workItem(ctx, r, "p185c", dir, spec, PlanItem{Num: 1, Text: "اكتب main.go"})
	ev, _ := e.Events("p185c", 0, 200)
	found := false
	for _, x := range ev {
		if x.Kind == "write" {
			if strings.TrimSpace(x.Text) == "كتب:  (المصدر: صيغة الملفات)" || x.Text == "كتب: " {
				t.Fatalf("سطر فاضي: %q", x.Text)
			}
			if strings.Contains(x.Text, "مفيش") && strings.Contains(x.Text, "اترفضت") {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("مفيش سطر بيقول إن الملفات اترفضت وليه")
	}
}
