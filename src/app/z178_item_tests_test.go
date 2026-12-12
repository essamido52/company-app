package app

import (
	"context"
	"strings"
	"testing"
	"time"
)

// z178: الفحوصات اللي بتفترض وجود تستات مش شغل النقطة. النقطة اللي بتكتب main.go
// مايتفشلش بسببها، والفحص النهائي هو اللي بيطلبها.
func TestZ178ItemIgnoresTheChecksThatNeedTests(t *testing.T) {
	ids, text := itemFailedGates([]GateResult{
		{ID: "build", Name: "go build", Applicable: true, Passed: true},
		{ID: "tests", Name: "تشغيل الاختبارات الفعلية", Applicable: true, Passed: false,
			Findings: []Finding{{Msg: "مفيش ولا اختبار في المشروع"}}},
		{ID: "clean", Name: "فحص نهائي على نسخة نظيفة", Applicable: true, Passed: false,
			Findings: []Finding{{Msg: "مفيش ولا اختبار في المشروع"}}},
		{ID: "integration", Name: "اختبارات تكامل فعلية على السيرفر", Applicable: true, Passed: false,
			Findings: []Finding{{Msg: "مفيش ولا اختبار بيضربه فعلا على HTTP"}}},
	})
	if len(ids) != 0 {
		t.Fatalf("فحوصات التستات اتحسبت فشل النقطة: %v %s", ids, text)
	}
	ids, _ = itemFailedGates([]GateResult{
		{ID: "build", Name: "go build", Applicable: true, Passed: false,
			Findings: []Finding{{Msg: "go build — exit status 1\nmain.go:3: undefined: x"}}},
	})
	if len(ids) != 1 || ids[0] != "build" {
		t.Fatalf("فشل البناء اتشال: %v", ids)
	}
}

// z178: المراجع بيكتب القيمة الافتراضية في سطر NOTES، والسطر ده بيتسجل.
func TestZ178AcceptedDefaultIsWrittenDown(t *testing.T) {
	rv := "VERDICT: PASS\nNOTES: افتراضي: go 1.20 واسم الموديول healthcheck — المواصفات ماسيبتوش\nالكود سليم."
	got := defaultsNote(rv)
	if !strings.Contains(got, "افتراضي") || !strings.Contains(got, "healthcheck") {
		t.Fatalf("الافتراضي مش متسجل: %q", got)
	}
	if defaultsNote("VERDICT: PASS\nكله تمام") != "" {
		t.Fatal("اخترع سطر افتراضي مش موجود")
	}
}

// z178: النقطة بتتقبل لما الفحص الوحيد اللي فشل هو «مفيش اختبارات»، والافتراضي بيتسجل.
func TestZ178ItemAcceptsWithNoTestsYetAndLogsTheDefault(t *testing.T) {
	g := testGW(t)
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 5, MinPass: 3,
		Gates: func(dir string) ([]GateResult, error) {
			return []GateResult{
				{ID: "build", Name: "go build", Applicable: true, Passed: true},
				{ID: "vet", Name: "go vet", Applicable: true, Passed: true},
				{ID: "empty-funcs", Name: "كشف الدوال الفاضية", Applicable: true, Passed: true},
				{ID: "tests", Name: "تشغيل الاختبارات الفعلية", Applicable: true, Passed: false,
					Findings: []Finding{{Msg: "مفيش ولا اختبار في المشروع"}}},
			}, nil
		},
		llm: func(ctx context.Context, hint, project string, msgs []Msg) (string, string, error) {
			if hint == "auto-strong!avoid="+"" || strings.Contains(msgs[0].Content, "مراجع مستقل") {
				return "VERDICT: PASS\nNOTES: افتراضي: go 1.20 — المواصفات ماسيبتوش", "reviewer", nil
			}
			return "=== FILE: main.go ===\npackage main\n\nfunc main() {}\n=== END ===\n", "fake-model", nil
		}}
	spec := "# سبي\nخدمة HTTP صغيرة\n"
	dir := scProject(t, g, "p178", map[string]string{"SPEC.md": spec, "go.mod": "module x\n"})
	if err := writeFileForTest(dir, ".spec-approved", specHash([]byte(spec))); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan("p178", "# مرحلة\n1. اكتب main.go\n"); err != nil {
		t.Fatal(err)
	}
	e := g.Eng
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: "p178", Status: "running"}}
	e.mu.Lock()
	e.runs["p178"] = r
	e.mu.Unlock()

	if ok := e.workItem(ctx, r, "p178", dir, spec, PlanItem{Num: 1, Text: "اكتب main.go"}); !ok {
		t.Fatal("النقطة اترفضت بسبب فحص تستات مش شغلها")
	}
	ev, err := e.Events("p178", 0, 200)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, x := range ev {
		if strings.Contains(x.Text, "افتراضي مقبول") && strings.Contains(x.Text, "go 1.20") {
			found = true
		}
	}
	if !found {
		t.Fatal("القيمة الافتراضية مش متسجلة في اللوج")
	}
}

// z178: المواصفات بتحسم القرارات التقنية بنفسها، فمش بتوصل للمراجع كسؤال مفتوح.
func TestZ178SpecPromptDecidesTechnicalValues(t *testing.T) {
	for _, want := range []string{"قرار صريح", "إصدار اللغة", "اسم الموديول", "ممنوع تحط فيه قرار تقني"} {
		if !strings.Contains(specSystem, want) {
			t.Fatalf("قاعدة القرارات التقنية ناقصة من برومبت المواصفات: %q", want)
		}
	}
	for _, want := range []string{"افتراضية معقولة", "NOTES:"} {
		if !strings.Contains(reviewerSystem, want) {
			t.Fatalf("قاعدة الافتراضي ناقصة من برومبت المراجع: %q", want)
		}
	}
}
