package app

// z256: وضع «قوالب» — قالب البوت بيولّد مشروع كامل على القرص، والفحوصات الحقيقية
// (RunGates) هي اللي بتقول إنه جاهز، مش الكود. ومن غير أي توكن حقيقي: المشروع
// بيتبني وبيعدّي اختباراته offline، والخطوة اليدوية (توكن تليجرام) بتتقال بعده.

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type z256ApplyResp struct {
	OK        bool              `json:"ok"`
	Ready     bool              `json:"ready"`
	Created   int               `json:"created"`
	Files     []scTemplateWrite `json:"files"`
	NextSteps []string          `json:"next_steps"`
	Message   string            `json:"message"`
	Diagnosis RepairDiagnosis   `json:"diagnosis"`
}

func z256Apply(t *testing.T, g *Gateway, template, project string) (int, z256ApplyResp, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	body := strings.NewReader(`{"template":"` + template + `","project":"` + project + `"}`)
	g.Handler().ServeHTTP(rec, localReq("POST", "http://127.0.0.1/api/templates/apply", body))
	var out z256ApplyResp
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Body.String()
}

// (١) القالب بيطلّع مشروع كامل، والفحوصات الحقيقية خضرا، والملفات المتوقعة موجودة.
func TestZ256BotTemplateIsReadyByRealGates(t *testing.T) {
	g := testGW(t)
	project := "z256bot"
	code, out, raw := z256Apply(t, g, "bot", project)
	if code != 200 {
		t.Fatalf("التطبيق رجع %d: %s", code, raw)
	}
	if !out.OK || !out.Ready {
		t.Fatalf("القالب مش جاهز: %s", raw)
	}
	dir := filepath.Join(g.P.Root, "projects", project)
	for _, name := range []string{"go.mod", "main.go", "main_test.go", "README.md"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("ملف متوقع مش موجود: %s", name)
		}
	}
	// الفحوصات الحقيقية من برّه الهاندلر: بناء + تستات على القرص.
	rs, err := RunGates(dir)
	if err != nil {
		t.Fatalf("الفحوصات ماتشغلتش: %v", err)
	}
	green := 0
	for _, r := range rs {
		if r.Applicable && r.Passed {
			green++
		}
		if r.ID == "build" && !r.Passed {
			t.Fatalf("فحص البناء مش أخضر: %+v", r)
		}
		if r.ID == "tests" && !r.Passed {
			t.Fatalf("فحص التستات مش أخضر: %+v", r)
		}
	}
	if green < 2 {
		t.Fatalf("عدد الفحوصات الخضرا أقل من المتوقع: %d", green)
	}
	t.Logf("READY: created=%d green_checks=%d ran=%d | %s", out.Created, green, out.Diagnosis.Ran, out.Message)
}

// (٢) من غير توكن حقيقي: المشروع بيعدّي من غير أي متغير بيئة، والاختبارات نفسها
// مابتحتاجش شبكة ولا توكن (التوكن بيتقرا وقت التشغيل بس).
func TestZ256BotTemplateNeedsNoRealToken(t *testing.T) {
	g := testGW(t)
	project := "z256bot2"
	code, out, raw := z256Apply(t, g, "bot", project)
	if code != 200 || !out.Ready {
		t.Fatalf("القالب مش جاهز من غير توكن (%d): %s", code, raw)
	}
	dir := filepath.Join(g.P.Root, "projects", project)
	src, err := os.ReadFile(filepath.Join(dir, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "TELEGRAM_BOT_TOKEN") {
		t.Fatal("القالب مش بيقرا التوكن من متغير البيئة")
	}
	// ممنوع أي توكن مكتوب جوه الملف
	for _, bad := range []string{"bot12345:", "AAH", "api.telegram.org/bot1"} {
		if strings.Contains(string(src), bad) {
			t.Fatalf("القالب فيه توكن مكتوب: %q", bad)
		}
	}
	testSrc, err := os.ReadFile(filepath.Join(dir, "main_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(testSrc), "httptest.NewServer") {
		t.Fatal("اختبار النداء لازم يستخدم سيرفر وهمي محلي، مش شبكة حقيقية")
	}
}

// (٣) الخطوة اليدوية بتتقال **بعد** ما المشروع يطلع أخضر، مش كشرط قبله.
func TestZ256ManualStepIsSaidAfterTheProjectIsGreen(t *testing.T) {
	g := testGW(t)
	_, out, raw := z256Apply(t, g, "bot", "z256bot3")
	if !out.Ready {
		t.Fatalf("المشروع مش أخضر فمفيش كلام عن الخطوات: %s", raw)
	}
	if len(out.NextSteps) == 0 {
		t.Fatalf("مفيش خطوات يدوية متقالة بعد النجاح: %s", raw)
	}
	all := strings.Join(out.NextSteps, " | ")
	t.Logf("NEXT STEPS: %s", all)
	if !strings.Contains(all, "BotFather") {
		t.Fatalf("الخطوة مش بتقول فين يجيب التوكن: %s", all)
	}
	if !strings.Contains(all, "TELEGRAM_BOT_TOKEN") {
		t.Fatalf("الخطوة مش بتقول إزاي يشغّله: %s", all)
	}
	if !strings.Contains(out.Message, "الفحوصات الحقيقية عدّت") {
		t.Fatalf("رسالة النجاح مش بتقول إن الفحوصات عدّت: %q", out.Message)
	}
}

// (٤) لو التوليد فشل: بيتقال فشل بسببه، ومابيتقالش «تم».
func TestZ256FailedTemplateSaysWhyAndNeverClaimsSuccess(t *testing.T) {
	g := testGW(t)
	project := "z256broken"
	dir := filepath.Join(g.P.Root, "projects", project)
	if err := os.MkdirAll(filepath.Join(dir, "main.go"), 0o755); err != nil { // مجلد مكان الملف
		t.Fatal(err)
	}
	// ملف واحد منهم موجود كمجلد: القالب بيتخطاه، والمشروع بيطلع مش جاهز.
	code, out, raw := z256Apply(t, g, "bot", project)
	if code == 200 {
		t.Fatalf("مشروع مش جاهز رجع 200: %s", raw)
	}
	if out.OK || out.Ready {
		t.Fatalf("مشروع مش جاهز اتحسب نجاح: %s", raw)
	}
	if !strings.Contains(raw, "مش جاهز") {
		t.Fatalf("السبب مش مكتوب: %s", raw)
	}
	if strings.Contains(raw, "\"ok\":true") {
		t.Fatalf("رد الفشل فيه ok:true: %s", raw)
	}

	// وفشل كتابة حقيقي: بحقن دالة كتابة بتفشل — نفس السلوك على كل المنصات.
	// (أذونات المجلدات مش طريقة لفرض فشل: 0o555 على ويندوز بيفضل قابل للكتابة.)
	oldWrite := scWriteAtomicFn
	scWriteAtomicFn = func(string, []byte, os.FileMode) error {
		return os.ErrPermission
	}
	t.Cleanup(func() { scWriteAtomicFn = oldWrite })
	code2, out2, raw2 := z256Apply(t, g, "bot", "z256writefail")
	if code2 == 200 || out2.OK {
		t.Fatalf("فشل الكتابة رجع %d: %s", code2, raw2)
	}
	if !strings.Contains(raw2, "ماحصلش") {
		t.Fatalf("فشل الكتابة مش مكتوب بسببه: %s", raw2)
	}
}

// (٥) قالب مش معروف: خطأ مفهوم، مش توليد صامت.
func TestZ256UnknownTemplateIsRefused(t *testing.T) {
	g := testGW(t)
	code, out, raw := z256Apply(t, g, "nope", "z256x")
	if code != 400 || out.OK {
		t.Fatalf("قالب مش معروف رجع %d: %s", code, raw)
	}
	if !strings.Contains(raw, "مش معروف") {
		t.Fatalf("الرسالة مش مفهومة: %s", raw)
	}
}
