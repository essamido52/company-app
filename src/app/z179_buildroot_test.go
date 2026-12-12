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

// z179: المشروع ممكن يكون في مجلد فرعي. لازم نلاقي go.mod جواه ونبني هناك.
func TestZ179FindsTheProjectFileInASubfolderAndBuildsThere(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "healthservice")
	if err := writeFileForTest(dir, "SPEC.md", "# سبي\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeFileForTest(dir, "healthservice/go.mod", "module healthservice\n\ngo 1.21\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeFileForTest(dir, "healthservice/main.go", "package main\n\nfunc main() {}\n"); err != nil {
		t.Fatal(err)
	}
	if got := buildRoot(dir); got != sub {
		t.Fatalf("مكان البناء %q، المفروض %q", got, sub)
	}
	rs, err := RunGates(dir)
	if err != nil {
		t.Fatal(err)
	}
	var build *GateResult
	for i := range rs {
		if rs[i].ID == "build" {
			build = &rs[i]
		}
	}
	if build == nil || !build.Applicable {
		t.Fatalf("فحص البناء ماتشغّلش على مشروع في مجلد فرعي: %+v", rs)
	}
	if !build.Passed {
		t.Fatalf("البناء فشل في المجلد الفرعي: %+v", build.Findings)
	}
	// نفس الشيء للبناء التلقائي: قبل كده كان بيقول «مفيش حاجة أعرف أبنيها».
	ab := buildOnly(dir)
	if ab.Kind != "go" || !ab.OK {
		t.Fatalf("البناء التلقائي مالاقاش المشروع في المجلد الفرعي: %+v", ab)
	}
}

// z179: نقطة هدفها ملف إعدادات ومالهاش أي فحص متاح بتتقبل لما مفيش فشل.
func TestZ179ConfigOnlyItemAcceptsWithZeroChecks(t *testing.T) {
	g := testGW(t)
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 5, MinPass: 3,
		Gates: func(dir string) ([]GateResult, error) { return []GateResult{}, nil },
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			if strings.Contains(msgs[0].Content, "مراجع مستقل") {
				return "VERDICT: PASS", "reviewer", nil
			}
			return "=== FILE: go.mod ===\nmodule healthservice\n\ngo 1.21\n=== END ===\n", "fake-model", nil
		}}
	spec := "# سبي\nخدمة\n"
	dir := scProject(t, g, "p179a", map[string]string{"SPEC.md": spec})
	if err := writeFileForTest(dir, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p179a", "# مرحلة\n1. اكتب go.mod\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p179a", Status: "running"}}
	e.mu.Lock()
	e.runs["p179a"] = r
	e.mu.Unlock()
	if ok := e.workItem(ctx, r, "p179a", dir, spec, PlanItem{Num: 1, Text: "اكتب go.mod"}); !ok {
		t.Fatal("نقطة go.mod اترفضت وهي مالهاش فحص متاح")
	}
}

// z179: رد من غير الصيغة بياخد محاولة تصحيح واحدة صريحة، ولو رد بالصيغة النقطة تكمل.
func TestZ179FormatlessReplyGetsOneCorrectiveTry(t *testing.T) {
	g := testGW(t)
	var calls int32
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 5, MinPass: 1,
		Gates: func(dir string) ([]GateResult, error) {
			return []GateResult{{ID: "build", Name: "go build", Applicable: true, Passed: true}}, nil
		},
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			n := atomic.AddInt32(&calls, 1)
			if strings.Contains(msgs[0].Content, "مراجع مستقل") {
				return "VERDICT: PASS", "reviewer", nil
			}
			if n == 1 {
				return "تمام، هعمل ملف main.go فيه خدمة صغيرة.", "fake-model", nil // مفيش صيغة
			}
			return "=== FILE: main.go ===\npackage main\n\nfunc main() {}\n=== END ===\n", "fake-model", nil
		}}
	spec := "# سبي\nخدمة\n"
	dir := scProject(t, g, "p179b", map[string]string{"SPEC.md": spec, "go.mod": "module x\n"})
	if err := writeFileForTest(dir, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p179b", "# مرحلة\n1. اكتب main.go\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p179b", Status: "running"}}
	e.mu.Lock()
	e.runs["p179b"] = r
	e.mu.Unlock()
	if ok := e.workItem(ctx, r, "p179b", dir, spec, PlanItem{Num: 1, Text: "اكتب main.go"}); !ok {
		t.Fatal("النقطة اتوقفت رغم إن التصحيح جاب الملفات")
	}
	if n := atomic.LoadInt32(&calls); n != 3 { // بناء + تصحيح + مراجعة
		t.Fatalf("عدد النداءات %d، المفروض ٣", n)
	}
	if _, err := os.Stat(filepath.Join(dir, "main.go")); err != nil {
		t.Fatalf("الملف ماتكتبش: %v", err)
	}
}
