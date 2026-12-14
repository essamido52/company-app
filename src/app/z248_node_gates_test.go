package app

import (
	"strings"
	"testing"
)

// z248: تستات مشروع Node جوه البرنامج، بأربع حالات صادقة: عدّى، فشل بسبب مكتوب،
// مفيش تستات (مش نجاح ومش فشل)، ومكتبات ناقصة أو Node مش منصب (غير متحقق).

func z248NodeProject(t *testing.T, pkg, testFile, testBody string) string {
	t.Helper()
	dir := t.TempDir()
	if err := writeFileForTest(dir, "package.json", pkg); err != nil {
		t.Fatal(err)
	}
	if testFile != "" {
		if err := writeFileForTest(dir, testFile, testBody); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// (١) نجاح: الأمر الحقيقي اشتغل، وكود الخروج اتسجل، والفحص عدّى.
func TestZ248PassingNodeTestRunsForRealAndPasses(t *testing.T) {
	if _, ok := nodeToolPath("node"); !ok {
		t.Fatal("Node لازم يكون منصب عشان الفحص ده يقيس اللي بيدّعيه")
	}
	dir := z248NodeProject(t,
		`{"name":"ok","version":"1.0.0","scripts":{"test":"node --test"}}`,
		"ok.test.js",
		"const {test} = require('node:test');\nconst assert = require('node:assert');\ntest('z248 ok', () => { assert.equal(2, 1 + 1); });\n")
	g := gateTests(dir, dirSourcesForTest(t, dir))
	if !g.Applicable || g.Unverified {
		t.Fatalf("الفحص ماطبّقش صح: %+v", g)
	}
	if !g.Passed {
		t.Fatalf("مشروع Node سليم ماتقبلش: %+v", g)
	}
	t.Logf("REAL NOTE:\n%s", g.Note)
	if !strings.Contains(g.Note, "npm") || !strings.Contains(g.Note, "exit 0") {
		t.Fatalf("الأمر وكود الخروج مش متسجلين: %q", g.Note)
	}
}

// (٢) فشل حقيقي: السبب والأمر وكود الخروج لازم يكونوا مكتوبين، ومش «غير متحقق».
func TestZ248FailingNodeTestFailsWithTheReasonAndExitCode(t *testing.T) {
	if _, ok := nodeToolPath("node"); !ok {
		t.Fatal("Node لازم يكون منصب عشان الفحص ده يقيس اللي بيدّعيه")
	}
	dir := z248NodeProject(t,
		`{"name":"bad","version":"1.0.0","scripts":{"test":"node --test"}}`,
		"bad.test.js",
		"const {test} = require('node:test');\nconst assert = require('node:assert');\ntest('z248 deliberately broken', () => { assert.equal(1, 2); });\n")
	g := gateTests(dir, dirSourcesForTest(t, dir))
	if !g.Applicable {
		t.Fatalf("فحص تستات Node ماتشغّلش: %+v", g)
	}
	if g.Passed {
		t.Fatalf("تست فاشل عدّى: %+v", g)
	}
	if g.Unverified {
		t.Fatalf("فشل حقيقي اتحسب غير متحقق: %+v", g)
	}
	if len(g.Findings) == 0 {
		t.Fatalf("مفيش سبب مكتوب للفشل: %+v", g)
	}
	msg := g.Findings[0].Msg
	t.Logf("REAL FINDING:\n%s", msg)
	for _, want := range []string{"npm", "test", "exit status", "z248 deliberately broken"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("سبب الفشل ناقص (%q): %s", want, msg)
		}
	}
}

// (٣) مفيش سكربت test: حقيقة تتقال، مش نجاح ومش فشل.
func TestZ248NoTestScriptIsNeitherPassNorFail(t *testing.T) {
	dir := z248NodeProject(t, `{"name":"none","version":"1.0.0","scripts":{"start":"node index.js"}}`, "", "")
	g := gateTests(dir, dirSourcesForTest(t, dir))
	if !g.Applicable {
		t.Fatalf("الفحص ماطبّقش: %+v", g)
	}
	if g.Passed {
		t.Fatalf("مشروع من غير تستات اتحسب نجاح: %+v", g)
	}
	if len(g.Findings) == 0 || !strings.Contains(g.Findings[0].Msg, "مفيش سكربت test") {
		t.Fatalf("مفيش سطر بيقول إن مفيش سكربت test: %+v", g.Findings)
	}
	if !noTestsOnly(g) {
		t.Fatal("غياب السكربت اتحسب فشل حقيقي")
	}
	if _, err := VerifyFinalGates(dir, []GateResult{g}, dirSourcesForTest(t, dir)); err != nil {
		t.Fatalf("غياب السكربت وقّف القبول كإنه فشل: %v", err)
	}
	kind, line := finalCheckLine(g)
	if kind != "info" || !strings.Contains(line, "مفيش اختبارات في المشروع") {
		t.Fatalf("السطر النهائي مش بيقول الحقيقة: %s %q", kind, line)
	}
}

// (٤) node_modules مش موجودة والتثبيت مكمّلش: البرنامج بيقول «محتاج npm install»
// ومابيدّعيش إن التستات فشلت، ومابيحسبهاش نجاح.
func TestZ248MissingNodeModulesIsSaidNotFakedAsTestFailure(t *testing.T) {
	if _, ok := nodeToolPath("node"); !ok {
		t.Fatal("Node لازم يكون منصب عشان الفحص ده يقيس اللي بيدّعيه")
	}
	// تثبيت بيفشل بسرعة ومن غير شبكة: سكربت preinstall بيرجع بكود خطأ.
	dir := z248NodeProject(t,
		`{"name":"deps","version":"1.0.0","scripts":{"preinstall":"node -e \"process.exit(1)\"","test":"node --test"}}`,
		"dep.test.js",
		"const {test} = require('node:test');\ntest('z248 dep', () => {});\n")
	g := gateTests(dir, dirSourcesForTest(t, dir))
	if !g.Applicable {
		t.Fatalf("الفحص ماطبّقش: %+v", g)
	}
	if g.Passed {
		t.Fatalf("مكتبات ناقصة اتحسبت نجاح: %+v", g)
	}
	if !g.Unverified {
		t.Fatalf("مكتبات ناقصة اتحسبت نتيجة تست حقيقية: %+v", g)
	}
	if len(g.Findings) != 0 {
		t.Fatalf("اتقال إن فيه تست فشل وهو ماشتغلش: %+v", g.Findings)
	}
	t.Logf("REAL WHY:\n%s", g.Why)
	if !strings.Contains(g.Why, "npm install") {
		t.Fatalf("السبب مش بيقول للمستخدم إنه محتاج npm install: %q", g.Why)
	}
	if strings.Contains(g.Note, "npm test — exit") {
		t.Fatalf("التستات اتحسبت واتشغلت والمكتبات ناقصة: %q", g.Note)
	}
	kind, line := finalCheckLine(g)
	if kind != "info" || !strings.Contains(line, "غير متحقق") {
		t.Fatalf("السطر النهائي مش بيقول إنه غير متحقق: %s %q", kind, line)
	}
}

// (٥) مفيش Node على الجهاز: بيتقال صريح، ومش بيعدي.
func TestZ248MissingNodeIsSaidPlainlyAndNeverPasses(t *testing.T) {
	// z250: التست بيفرض غياب Node بنفسه عن طريق نقطة الحقن، مش بيتخطى.
	// (التخطي كان بيخلي الـmatrix يحسبه فشل، والفحص ماكانش بيقيس حاجة.)
	old := nodeToolPath
	nodeToolPath = func(string) (string, bool) { return "", false }
	t.Cleanup(func() { nodeToolPath = old })
	dir := z248NodeProject(t,
		`{"name":"nonode","version":"1.0.0","scripts":{"test":"node --test"}}`,
		"x.test.js", "const {test} = require('node:test');\ntest('x', () => {});\n")
	g := gateTests(dir, dirSourcesForTest(t, dir))
	if !g.Applicable || !g.Unverified {
		t.Fatalf("غياب Node لازم يبقى غير متحقق: %+v", g)
	}
	if g.Passed {
		t.Fatalf("غياب Node اتحسب نجاح: %+v", g)
	}
	t.Logf("REAL WHY:\n%s", g.Why)
	if !strings.Contains(g.Why, "Node") || !strings.Contains(g.Why, "مش منصب") {
		t.Fatalf("السبب مش بيقول إن Node مش منصب: %q", g.Why)
	}
}
