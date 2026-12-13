package app

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// z191: النقطة اللي مش عن سيرفر: أي سيرفر أو منفذ في الرد بيترفض بسبب واضح.
func TestZ191ServerOutOfScopeIsRefused(t *testing.T) {
	if why := itemScopeViolation("اكتب ملف go.mod فيه اسم الموديول", []fileOut{
		{Path: "main.go", Content: "package main\n\nimport \"net/http\"\n\nfunc main() { http.ListenAndServe(\":8080\", nil) }\n"},
	}); why == "" {
		t.Fatal("سيرفر بره نطاق النقطة اتقبل")
	}
	if why := itemScopeViolation("اعمل endpoint /health على منفذ 8080", []fileOut{
		{Path: "main.go", Content: "package main\n\nfunc main() { http.ListenAndServe(\":8080\", nil) }\n"},
	}); why != "" {
		t.Fatalf("النقطة طلبت سيرفر والرد اترفض: %s", why)
	}
}

// z191: هالو ورلد مش مقبول لما النقطة بتطلب endpoint.
func TestZ191HelloWorldIsRefused(t *testing.T) {
	if why := helloWorldViolation("اعمل endpoint /health بيرجع ok", []fileOut{
		{Path: "main.go", Content: "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"Hello, World!\") }\n"},
	}); why == "" {
		t.Fatal("هالو ورلد اتقبل لنقطة بتطلب endpoint")
	}
	if why := helloWorldViolation("اعمل endpoint /health بيرجع ok", []fileOut{
		{Path: "main.go", Content: "package main\n\nimport \"net/http\"\n\nfunc main() { http.HandleFunc(\"/health\", h); http.ListenAndServe(\":8080\", nil) }\n"},
	}); why != "" {
		t.Fatalf("سيرفر فيه /health اترفض: %s", why)
	}
}

// z191: تست متخطّى دائمًا أو بلا تأكيد = فحص فاشل.
func TestZ191SkippedOrAssertionlessTestsFail(t *testing.T) {
	skipped := gateTrivial([]srcFile{{Rel: "main_test.go", Ext: ".go", IsTest: true,
		Lines: []string{"package main", "func TestX(t *testing.T) {", "\tt.Skip(\"later\")", "}"}}})
	if skipped.Passed {
		t.Fatal("تست متخطّى دائمًا عدّى")
	}
	empty := gateTrivial([]srcFile{{Rel: "main_test.go", Ext: ".go", IsTest: true,
		Lines: []string{"package main", "func TestX(t *testing.T) {", "}"}}})
	if empty.Passed {
		t.Fatal("تست بلا أي تأكيد عدّى")
	}
	good := gateTrivial([]srcFile{{Rel: "main_test.go", Ext: ".go", IsTest: true,
		Lines: []string{"package main", "func TestX(t *testing.T) {", "\tif Add(1, 2) != 3 { t.Fatal(\"bad\") }", "}"}}})
	if !good.Passed {
		t.Fatalf("تست حقيقي اترفض: %+v", good.Findings)
	}
}

// z191: سبب فشل go test الحقيقي بيتجمع من المخرج (اسم الاختبار وأسطر الأخطاء).
func TestZ191TestFailureDigestKeepsTheRealReason(t *testing.T) {
	out := "--- FAIL: TestHealth (0.00s)\n    main_test.go:12: got 404 want 200\nFAIL\nFAIL\thealthservice\t0.01s\n"
	d := testFailureDigest(out)
	if !strings.Contains(d, "TestHealth") || !strings.Contains(d, "main_test.go:12") {
		t.Fatalf("السبب الحقيقي مش في الملخص: %q", d)
	}
}

// z191: الصيغة إلزامية كل محاولة، ونفس المحتوى الفاشل مايتعادش.
func TestZ191FormatIsEnforcedOnEveryAttemptAndSameContentIsRefused(t *testing.T) {
	g := testGW(t)
	var calls int32
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 3, MinPass: 1,
		Gates: func(dir string) ([]GateResult, error) {
			return []GateResult{{ID: "build", Name: "go build", Applicable: true, Passed: false,
				Findings: []Finding{{Msg: fmt.Sprintf("سبب %d", atomic.LoadInt32(&calls))}}}}, nil
		},
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			atomic.AddInt32(&calls, 1)
			last := msgs[len(msgs)-1].Content
			if strings.Contains(last, "ابعت الملف") {
				return "=== FILE: main.go ===\npackage main\n\nfunc main() {}\n=== END ===\n", "fake-model", nil
			}
			// المحاولة العادية بترد كلام من غير صيغة
			return "هعمل الملف حالًا.", "fake-model", nil
		}}
	spec := "# سبي\nخدمة\n"
	dir := scProject(t, g, "p191", map[string]string{"SPEC.md": spec, "go.mod": "module x\n"})
	if err := writeFileForTest(dir, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p191", "# مرحلة\n1. اكتب main.go\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p191", Status: "running"}}
	e.mu.Lock()
	e.runs["p191"] = r
	e.mu.Unlock()
	e.workItem(ctx, r, "p191", dir, spec, PlanItem{Num: 1, Text: "اكتب main.go"})
	ev, _ := e.Events("p191", 0, 400)
	correctives, sameContent := 0, false
	for _, x := range ev {
		if strings.Contains(x.Text, "ببعت طلب تصحيح") {
			correctives++
		}
		if strings.Contains(x.Text, "نفس الملفات بالحرف") {
			sameContent = true
		}
	}
	if correctives < 2 {
		t.Fatalf("طلب التصحيح مش لكل محاولة (%d)", correctives)
	}
	if !sameContent {
		t.Fatal("إعادة نفس المحتوى الفاشل ماتمنعتش")
	}
}
