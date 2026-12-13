package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// z181: الرد المش بالصيغة مابيقفش النقطة. بترجع للمحاولة الجاية والتصعيد بيكمل،
// والوقف بس عند سقف المحاولات بسبب مكتوب.
func TestZ181FormatlessReplyEscalatesToTheCapNotAnInstantStop(t *testing.T) {
	g := testGW(t)
	var calls int32
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 5, MinPass: 1,
		Gates: func(dir string) ([]GateResult, error) { return []GateResult{}, nil },
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			atomic.AddInt32(&calls, 1)
			return "هعمل الملف حالًا، بس مش بالصيغة.", "fake-model", nil
		}}
	spec := "# سبي\nخدمة\n"
	dir := scProject(t, g, "p181", map[string]string{"SPEC.md": spec, "go.mod": "module x\n"})
	if err := writeFileForTest(dir, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p181", "# مرحلة\n1. اكتب main.go\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p181", Status: "running"}}
	e.mu.Lock()
	e.runs["p181"] = r
	e.mu.Unlock()

	if ok := e.workItem(ctx, r, "p181", dir, spec, PlanItem{Num: 1, Text: "اكتب main.go"}); ok {
		t.Fatal("النقطة اتقبلت من غير ملفات")
	}
	if n := atomic.LoadInt32(&calls); n < 5 { // ٥ محاولات (+ تصحيح واحد)
		t.Fatalf("عدد النداءات %d، المفروض توصل للسقف مش تقف بدري", n)
	}
	ev, _ := e.Events("p181", 0, 300)
	capped, stopped := false, false
	for _, x := range ev {
		if strings.Contains(x.Text, "ردين ورا بعض من غير صيغة الملفات") {
			stopped = true
		}
		if strings.Contains(x.Text, "اتوقفت بعد 5 محاولات") {
			capped = true
		}
	}
	if stopped {
		t.Fatal("لسه بيوقف فورًا على ردين من غير صيغة")
	}
	if !capped {
		t.Fatal("مفيش سطر وقف عند السقف بسبب مكتوب")
	}
}

// z181: الملفات اللي البرنامج بيكتبها بتتنسق بـgofmt -w قبل الفحص.
func TestZ181GoFilesAreFormattedBeforeTheChecks(t *testing.T) {
	g := testGW(t)
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 2, MinPass: 1,
		Gates: func(dir string) ([]GateResult, error) {
			return []GateResult{{ID: "build", Name: "go build", Applicable: true, Passed: true}}, nil
		},
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			if strings.Contains(msgs[0].Content, "مراجع مستقل") {
				return "VERDICT: PASS", "reviewer", nil
			}
			return "=== FILE: main.go ===\npackage main\n\nfunc main()   {\n\t\tx:=1\n\t_=x\n}\n=== END ===\n", "fake-model", nil
		}}
	spec := "# سبي\nخدمة\n"
	dir := scProject(t, g, "p181b", map[string]string{"SPEC.md": spec, "go.mod": "module x\n"})
	if err := writeFileForTest(dir, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p181b", "# مرحلة\n1. اكتب main.go\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p181b", Status: "running"}}
	e.mu.Lock()
	e.runs["p181b"] = r
	e.mu.Unlock()
	if ok := e.workItem(ctx, r, "p181b", dir, spec, PlanItem{Num: 1, Text: "اكتب main.go"}); !ok {
		t.Fatal("النقطة اترفضت")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	if strings.Contains(body, "func main()   {") || strings.Contains(body, "x:=1") {
		t.Fatalf("الملف ماتنسقش قبل الفحص:\n%s", body)
	}
	if !strings.Contains(body, "x := 1") || !strings.Contains(body, "_ = x") {
		t.Fatalf("الملف مش متنسق زي gofmt:\n%s", body)
	}
}
