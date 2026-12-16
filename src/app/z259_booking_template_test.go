package app

// z259: قالب «حجز مواعيد» بنفس معايير قالب البوت: الفحوصات الحقيقية هي اللي تقول
// جاهز، ومن غير أي خدمة خارجية أو مفتاح، والخطوات اليدوية بعد الأخضر.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestZ259BookingTemplateIsReadyByRealGates(t *testing.T) {
	g := testGW(t)
	project := "z259booking"
	code, out, raw := z256Apply(t, g, "booking", project)
	if code != 200 || !out.OK || !out.Ready {
		t.Fatalf("قالب الحجز مش جاهز (%d): %s", code, raw)
	}
	dir := filepath.Join(g.P.Root, "projects", project)
	for _, name := range []string{"go.mod", "main.go", "main_test.go", "README.md"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("ملف متوقع مش موجود: %s", name)
		}
	}
	// فحوصات حقيقية من برّه الهاندلر: البناء والتستات على القرص.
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

// من غير أي خدمة خارجية: مفيش عناوين خارجية ولا مفاتيح في القالب، والاختبارات محلية.
func TestZ259BookingTemplateNeedsNothingExternal(t *testing.T) {
	g := testGW(t)
	project := "z259booking2"
	code, out, raw := z256Apply(t, g, "booking", project)
	if code != 200 || !out.Ready {
		t.Fatalf("القالب مش جاهز (%d): %s", code, raw)
	}
	dir := filepath.Join(g.P.Root, "projects", project)
	mainSrc, err := os.ReadFile(filepath.Join(dir, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	// عناوين خارجية = اعتماد على خدمة برّه. localhost مسموح لأنه عنوان العرض بس.
	src := string(mainSrc)
	if strings.Contains(src, "https://") {
		t.Fatal("القالب فيه عنوان https خارجي — لازم يتبني offline")
	}
	for _, line := range strings.Split(src, "\n") {
		if i := strings.Index(line, "http://"); i >= 0 && !strings.Contains(line[i:], "http://localhost") {
			t.Fatalf("القالب فيه عنوان خارجي: %q", strings.TrimSpace(line))
		}
	}
	for _, bad := range []string{"API_KEY", "TOKEN", "getenv(\"API"} {
		if strings.Contains(strings.ToUpper(src), strings.ToUpper(bad)) {
			t.Fatalf("القالب محتاج مفتاح (%q) — لازم يشتغل من غير مفاتيح", bad)
		}
	}
	testSrc, err := os.ReadFile(filepath.Join(dir, "main_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(testSrc), "httptest") {
		t.Fatal("اختبارات القالب مش محلية (httptest)")
	}
	// والخطوات اليدوية بتتقال بعد الأخضر: تشغيل + منفذ.
	steps := strings.Join(out.NextSteps, " | ")
	t.Logf("NEXT STEPS: %s", steps)
	if !strings.Contains(steps, "go run .") || !strings.Contains(steps, "PORT=") {
		t.Fatalf("الخطوات اليدوية ناقصة: %s", steps)
	}
}

// القالب المسجّل في القايمة: الاسم والمعرّف بيتعرضوا للشاشة.
func TestZ259BookingTemplateIsListed(t *testing.T) {
	tpl, ok := scFindTemplate("booking")
	if !ok {
		t.Fatal("قالب الحجز مش مسجّل")
	}
	if tpl.Name == "" || tpl.Description == "" {
		t.Fatalf("القالب من غير اسم أو وصف: %+v", tpl)
	}
	if len(tpl.Files) < 4 {
		t.Fatalf("ملفات القالب ناقصة: %d", len(tpl.Files))
	}
}
