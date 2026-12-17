package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 198: المراجع بيحكم على السلوك مش على الأسلوب: ممنوع يطلب اسم دالة أو طريقة تنفيذ،
// والمطلوب إنه يتأكد إن الاختبار بيكشف الغلط فعلًا.
func TestZ198ReviewerJudgesBehaviourNotStyle(t *testing.T) {
	for _, want := range []string{
		"بتحكم على السلوك مش على الأسلوب",
		"شغّله بقيمة متوقعة غلط",
		"ممنوع تطلب اسم دالة معيّن أو أسلوب تنفيذ معيّن",
		"ده PASS",
	} {
		if !strings.Contains(reviewerSystem, want) {
			t.Fatalf("قاعدة ناقصة من برومبت المراجع: %q", want)
		}
	}
	// القاعدة القديمة بتاعة القيم الافتراضية لسه موجودة
	if !strings.Contains(reviewerSystem, "افتراضي") {
		t.Fatal("قاعدة الافتراضي اتشالت من برومبت المراجع")
	}
}

// 198: نص رفض المراجع بيتنقل للمحاولة الجاية كامل، مش سطر مقصوص.
func TestZ198ReviewerRejectionCarriedVerbatim(t *testing.T) {
	rv := "VERDICT: FAIL\n1) الاختبار مش بيثبت إنه بيكشف الغلط: شغّلته بقيمة 500 وعدّى.\n2) مفيش حالة نص غلط."
	got := reviewerRejectFeedback(rv)
	if !strings.Contains(got, "المراجع رفض") {
		t.Fatalf("السبب مش معنون: %q", got)
	}
	if !strings.Contains(got, "شغّلته بقيمة 500 وعدّى") || !strings.Contains(got, "حالة نص غلط") {
		t.Fatalf("نص الرفض اتقص: %q", got)
	}
}

// 198: ٦٠٪ كان رقم من عندنا. الحد الأدنى بيتاخد من المشروع نفسه بس.
func TestZ198CoverageThresholdOnlyWhenProjectAsks(t *testing.T) {
	cases := []struct {
		pkg   string
		want  int
		asked bool
	}{
		{`{"scripts":{"test":"node --test"}}`, 0, false},
		{`{"scripts":{"test":"node --test --test-coverage-lines=85"}}`, 85, true},
		{`{"scripts":{"test":"node --test"},"coverageThreshold":70}`, 70, true},
		{`{"scripts":{"test":"node --test --test-coverage-lines=0"}}`, 0, false},
	}
	for i, c := range cases {
		got, asked := coverageWant([]byte(c.pkg))
		if got != c.want || asked != c.asked {
			t.Fatalf("حالة %d: طلع %d/%v بدل %d/%v", i, got, asked, c.want, c.asked)
		}
	}
}

func covProject(t *testing.T, testScript string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "test"), 0o755); err != nil {
		t.Fatal(err)
	}
	pkg := `{"name":"p","scripts":{"test":"` + testScript + `"}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(pkg), 0o644); err != nil {
		t.Fatal(err)
	}
	// ملف مغطي وملف مش مغطي: التغطية الكلية أقل من ٦٠٪
	if err := os.WriteFile(filepath.Join(dir, "src", "a.js"), []byte("exports.a = () => 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bjs := "exports.b = () => {\n  return 2;\n};\nexports.c = () => {\n  return 3;\n};\nexports.d = () => {\n  return 4;\n};\n"
	if err := os.WriteFile(filepath.Join(dir, "src", "b.js"), []byte(bjs), 0o644); err != nil {
		t.Fatal(err)
	}
	tst := "const {test}=require('node:test');const assert=require('assert');\nconst m=require('../src/a.js');const n=require('../src/b.js');\ntest('a',()=>{assert.equal(m.a(),1);assert.equal(n.b(),2)});\n"
	if err := os.WriteFile(filepath.Join(dir, "test", "a.test.js"), []byte(tst), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// 198: التغطية الملاحظة مابتفشّلش نقطة، وبتظهر كملاحظة في التقرير.
func TestZ198CoverageIsANoteNotAnItemGate(t *testing.T) {
	dir := covProject(t, "node --test")
	r := gateCoverage(dir, nil)
	if r.Unverified || !r.Applicable {
		t.Skip("ENV-SKIP: node --test --experimental-test-coverage مش متاح هنا: " + r.Why)
	}
	if !r.Passed {
		t.Fatalf("التغطية وقفت المشروع من غير ما المشروع يطلب حد أدنى: %+v", r.Findings)
	}
	if !strings.Contains(r.Note, "ملاحظة") {
		t.Fatalf("مفيش ملاحظة تغطية في التقرير: %q", r.Note)
	}
	// حتى لو الفحص رجع فاشل لأي سبب، مايوقفش النقطة
	failed := GateResult{ID: "coverage", Name: "تغطية الاختبارات", Applicable: true, Passed: false,
		Findings: []Finding{{Msg: "التغطية 25.33٪ وأقل من ٦٠٪"}}}
	if err := VerifyItemGates(dir, []GateResult{
		{ID: "build", Name: "build", Applicable: true, Passed: true}, failed}, nil); err != nil {
		t.Fatalf("التغطية وقفت نقطة: %v", err)
	}
	if ids, txt := itemFailedGates([]GateResult{failed}); len(ids) != 0 || txt != "" {
		t.Fatalf("التغطية دخلت في فشل النقطة: %v %q", ids, txt)
	}
}

// 198: لو المشروع نفسه طلب حد أدنى، التغطية بتبقى فحص حقيقي.
func TestZ198CoverageEnforcedWhenProjectAsks(t *testing.T) {
	dir := covProject(t, "node --test --test-coverage-lines=100")
	r := gateCoverage(dir, nil)
	if r.Unverified {
		t.Skip("ENV-SKIP: node --test --experimental-test-coverage مش متاح هنا: " + r.Why)
	}
	if r.Passed {
		t.Fatalf("المشروع طالب ١٠٠٪ والتغطية أقل، والفحص عدّى: %q", r.Note)
	}
	if len(r.Findings) == 0 || !strings.Contains(r.Findings[0].Msg, "طالب 100") {
		t.Fatalf("سبب الفشل مش بيقول المطلوب: %+v", r.Findings)
	}
}
