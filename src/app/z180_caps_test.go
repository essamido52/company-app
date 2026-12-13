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

// z180: الحروف غير القياسية بتتنظف قبل الكتابة، وكل تغيير بيتقال.
func TestZ180NonASCIIPunctuationIsCleanedBeforeWriting(t *testing.T) {
	got, notes := asciiFix("main_test.go", "if x ⟪ 1 {\n\tfmt.Println(“سليم”)\n}\n")
	if strings.ContainsAny(got, "⟪⟫“”") {
		t.Fatalf("الحروف لسه موجودة: %q", got)
	}
	if !strings.Contains(got, "if x ( 1 {") || !strings.Contains(got, "\"سليم\"") {
		t.Fatalf("التحويل غلط: %q", got)
	}
	if len(notes) != 3 {
		t.Fatalf("عدد التغييرات المتسجل %d، المفروض ٣: %v", len(notes), notes)
	}
	// النص العادي (ماركداون) مش بيتلمس
	md, mnotes := asciiFix("README.md", "«اقتباس» — شرطة")
	if md != "«اقتباس» — شرطة" || len(mnotes) != 0 {
		t.Fatalf("ملف مستندات اتغير: %q %v", md, mnotes)
	}
}

// z180: لما سبب الرفض بيتغير كل مرة، النقطة بتكمل لسقف المحاولات وتتوقف بسبب مكتوب.
func TestZ180DifferentReasonsRunToTheCapWithAWrittenReason(t *testing.T) {
	g := testGW(t)
	var n int32
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 3, MinPass: 1,
		Gates: func(dir string) ([]GateResult, error) {
			i := atomic.LoadInt32(&n)
			return []GateResult{{ID: "build", Name: "go build", Applicable: true, Passed: false,
				Findings: []Finding{{Msg: fmt.Sprintf("سبب رقم %d مختلف", i)}}}}, nil
		},
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			atomic.AddInt32(&n, 1)
			return "=== FILE: main.go ===\npackage main\n\nfunc main() {}\n=== END ===\n", "fake-model", nil
		}}
	spec := "# سبي\nخدمة\n"
	dir := scProject(t, g, "p180", map[string]string{"SPEC.md": spec, "go.mod": "module x\n"})
	if err := writeFileForTest(dir, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p180", "# مرحلة\n1. اكتب main.go\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p180", Status: "running"}}
	e.mu.Lock()
	e.runs["p180"] = r
	e.mu.Unlock()

	if ok := e.workItem(ctx, r, "p180", dir, spec, PlanItem{Num: 1, Text: "اكتب main.go"}); ok {
		t.Fatal("النقطة اتقبلت والفحص فاشل")
	}
	if calls := atomic.LoadInt32(&n); calls != 3 {
		t.Fatalf("عدد المحاولات %d، المفروض ٣ (السقف)", calls)
	}
	ev, err := e.Events("p180", 0, 200)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, x := range ev {
		if strings.Contains(x.Text, "اتوقفت بعد 3 محاولات") && strings.Contains(x.Text, "آخر سبب رفض") {
			found = true
		}
		if strings.Contains(x.Text, "حلقة متكررة") {
			t.Fatalf("اتوقفت كأنها حلقة والسبب بيتغير: %s", x.Text)
		}
	}
	if !found {
		t.Fatal("مفيش سطر بيقول وقفت بعد كام محاولة وليه")
	}
}

// z180: لو التصحيح فشل مرة، النقطة تتوقف بسبب واضح بدل ما تلف.
func TestZ180SecondFormatlessReplyStopsTheItem(t *testing.T) {
	g := testGW(t)
	var calls int32
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 5, MinPass: 1,
		Gates: func(dir string) ([]GateResult, error) { return []GateResult{}, nil },
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			atomic.AddInt32(&calls, 1)
			return "هعمل الملف حالًا، بس مش بالصيغة.", "fake-model", nil
		}}
	spec := "# سبي\nخدمة\n"
	dir := scProject(t, g, "p180b", map[string]string{"SPEC.md": spec, "go.mod": "module x\n"})
	if err := writeFileForTest(dir, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p180b", "# مرحلة\n1. اكتب main.go\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p180b", Status: "running"}}
	e.mu.Lock()
	e.runs["p180b"] = r
	e.mu.Unlock()

	if ok := e.workItem(ctx, r, "p180b", dir, spec, PlanItem{Num: 1, Text: "اكتب main.go"}); ok {
		t.Fatal("النقطة اتقبلت من غير ملفات")
	}
	if n := atomic.LoadInt32(&calls); n != 2 { // المحاولة + التصحيح، وبعدها وقف
		t.Fatalf("عدد النداءات %d، المفروض ٢", n)
	}
	ev, _ := e.Events("p180b", 0, 200)
	found := false
	for _, x := range ev {
		if strings.Contains(x.Text, "ردين ورا بعض من غير صيغة الملفات") {
			found = true
		}
	}
	if !found {
		t.Fatal("مفيش سطر بيقول ليه النقطة اتوقفت")
	}
	if _, err := os.Stat(filepath.Join(dir, "main.go")); err == nil {
		t.Fatal("اتكتب ملف من رد مش بالصيغة")
	}
}
