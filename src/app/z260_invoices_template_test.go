package app

// z260: قالب «فواتير» بنفس المعايير: فحوصات حقيقية، من غير أي خدمة خارجية،
// والخطوات اليدوية بعد الأخضر.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestZ260InvoicesTemplateIsReadyByRealGates(t *testing.T) {
	g := testGW(t)
	project := "z260invoices"
	code, out, raw := z256Apply(t, g, "invoices", project)
	if code != 200 || !out.OK || !out.Ready {
		t.Fatalf("قالب الفواتير مش جاهز (%d): %s", code, raw)
	}
	dir := filepath.Join(g.P.Root, "projects", project)
	for _, name := range []string{"go.mod", "main.go", "main_test.go", "README.md"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("ملف متوقع مش موجود: %s", name)
		}
	}
	rs, err := RunGates(dir)
	if err != nil {
		t.Fatalf("الفحوصات ماتشغلتش: %v", err)
	}
	for _, r := range rs {
		if r.ID == "build" && !r.Passed {
			t.Fatalf("فحص البناء مش أخضر: %+v", r)
		}
		if r.ID == "tests" && !r.Passed {
			t.Fatalf("فحص التستات مش أخضر: %+v", r)
		}
	}
	t.Logf("READY: created=%d ran=%d | %s", out.Created, out.Diagnosis.Ran, out.Message)
}

func TestZ260InvoicesTemplateNeedsNothingExternal(t *testing.T) {
	g := testGW(t)
	project := "z260invoices2"
	code, out, raw := z256Apply(t, g, "invoices", project)
	if code != 200 || !out.Ready {
		t.Fatalf("القالب مش جاهز (%d): %s", code, raw)
	}
	dir := filepath.Join(g.P.Root, "projects", project)
	src, err := os.ReadFile(filepath.Join(dir, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), "https://") {
		t.Fatal("القالب فيه عنوان خارجي — لازم يتبني offline")
	}
	for _, line := range strings.Split(string(src), "\n") {
		if i := strings.Index(line, "http://"); i >= 0 && !strings.Contains(line[i:], "http://localhost") {
			t.Fatalf("القالب فيه عنوان خارجي: %q", strings.TrimSpace(line))
		}
	}
	// حساب الفلوس بيتقاس على أرقام معروفة، مش على كلام.
	testSrc, err := os.ReadFile(filepath.Join(dir, "main_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"250.5", "35.07", "285.57"} {
		if !strings.Contains(string(testSrc), want) {
			t.Fatalf("اختبار الحساب مش بيتأكد من الرقم %s", want)
		}
	}
	steps := strings.Join(out.NextSteps, " | ")
	t.Logf("NEXT STEPS: %s", steps)
	if !strings.Contains(steps, "go run .") {
		t.Fatalf("الخطوات اليدوية ناقصة: %s", steps)
	}
}

func TestZ260AllThreeTemplatesAreListed(t *testing.T) {
	for _, id := range []string{"bot", "booking", "invoices"} {
		if _, ok := scFindTemplate(id); !ok {
			t.Fatalf("القالب %q مش مسجّل", id)
		}
	}
}
