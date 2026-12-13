package app

import (
	"strings"
	"testing"
)

// 204: نقطة تأسيس (pyproject/package.json/__init__/هيكل مجلدات) مابتتحبسش بفحص
// تشغيل التستات، والفحص النهائي هو اللي بيتحاسب عليه.
func TestZ204ScaffoldingItemIsNotStoppedByTestsGates(t *testing.T) {
	dir := t.TempDir()
	rs := []GateResult{
		{ID: "build", Name: "بناء الكود", Applicable: true, Passed: true},
		{ID: "tests", Name: "تشغيل الاختبارات الفعلية", Applicable: true, Passed: false,
			Findings: []Finding{{Msg: "مفيش اختبارات Python في المشروع"}}},
		{ID: "clean-copy", Name: "فحص نهائي على نسخة نظيفة", Applicable: true, Passed: false,
			Findings: []Finding{{Msg: "مفيش اختبارات Python في المشروع"}}},
	}
	pyproject := []fileOut{{Path: "pyproject.toml", Content: "[project]\nname = \"tiny_lm\"\nversion = \"0.1\"\n"}}
	item := "إنشاء pyproject.toml لتعريف حزمة tiny_lm ومتطلبات Python"
	if !itemIsScaffolding(item, pyproject) {
		t.Fatal("نقطة إنشاء pyproject.toml مش متعرفة كتأسيس")
	}
	if err := VerifyItemGates(dir, rs, pyproject, item); err != nil {
		t.Fatalf("نقطة التأسيس اتحبست بفحص التستات: %v", err)
	}

	// نقطة كود حقيقي لسه بتتحاسب على التستات لما التستات بتفشل فعلًا
	code := []fileOut{{Path: "src/tiny_lm/model.py", Content: strings.Repeat("import numpy as np\n", 20)}}
	codeItem := "تنفيذ multi-head attention في src/tiny_lm/model.py"
	if itemIsScaffolding(codeItem, code) {
		t.Fatal("نقطة كود حقيقي اتعرفت كتأسيس")
	}
	realFail := []GateResult{
		{ID: "build", Name: "بناء الكود", Applicable: true, Passed: true},
		{ID: "tests", Name: "تشغيل الاختبارات الفعلية", Applicable: true, Passed: false,
			Findings: []Finding{{Msg: "2 tests failed: test_attention"}}},
	}
	if err := VerifyItemGates(dir, realFail, code, codeItem); err == nil {
		t.Fatal("نقطة كود عدّت مع فشل تستات حقيقي")
	}
	// ونفس الفشل على نقطة تأسيس بيتأجل للفحص النهائي
	if err := VerifyItemGates(dir, realFail, pyproject, item); err != nil {
		t.Fatalf("فشل تستات وقف نقطة تأسيس: %v", err)
	}

	// نقطة عن التستات نفسها: الفحص شغلها
	testItem := "ضيف tests/test_tokenizer.py يختبر التوكنيزر"
	if itemIsScaffolding(testItem, []fileOut{{Path: "tests/test_tokenizer.py", Content: "def test_x():\n    assert 1\n"}}) {
		t.Fatal("نقطة التستات اتعرفت كتأسيس")
	}
}

// 204: رفض المراجع من غير سبب مايتحسبش رفض، ومايتحولش لسبب وقف.
func TestZ204EmptyReviewerRejectionIsNotARejection(t *testing.T) {
	for _, rv := range []string{"", "   ", "VERDICT: FAIL", "VERDICT: FAIL\n", "verdict: fail", "VERDICT: FAIL\n-"} {
		if !reviewerSaysNothing(rv) {
			t.Fatalf("رفض فاضي اتحسب رفض حقيقي: %q", rv)
		}
	}
	for _, rv := range []string{
		"VERDICT: FAIL\n1) الاختبار مش بيثبت إنه بيكشف الغلط",
		"VERDICT: FAIL\n- ملف model.py ناقص attention",
	} {
		if reviewerSaysNothing(rv) {
			t.Fatalf("رفض فيه سبب اتحسب فاضي: %q", rv)
		}
	}
	if !strings.Contains(reviewerNoReasonText, "بدون سبب") {
		t.Fatalf("نص السبب مش واضح: %q", reviewerNoReasonText)
	}
}
