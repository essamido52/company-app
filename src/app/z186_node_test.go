package app

import (
	"strings"
	"testing"
)

// z186: مشروع Node فيه سكربت test، والتست بيفشل: الفحص بيمسكه ويقول الأمر وكود الخروج.
func TestZ186FailingNodeTestIsCaughtWithTheRealOutput(t *testing.T) {
	if _, ok := toolPath("npm"); !ok {
		t.Skip("ENV-SKIP: npm مش منصب على الجهاز ده")
	}
	dir := t.TempDir()
	pkg := `{"name":"x","version":"1.0.0","scripts":{"test":"node --test"}}`
	if err := writeFileForTest(dir, "package.json", pkg); err != nil {
		t.Fatal(err)
	}
	if err := writeFileForTest(dir, "app.test.js", "const {test} = require('node:test');\nconst assert = require('node:assert');\ntest('fails', () => { assert.equal(1, 2); });\n"); err != nil {
		t.Fatal(err)
	}
	g := gateTests(dir, dirSourcesForTest(t, dir))
	if !g.Applicable {
		t.Fatalf("فحص تستات Node ماتشغّلش: %+v", g)
	}
	if g.Passed {
		t.Fatalf("تست فاشل عدّى: %+v", g)
	}
	msg := g.Findings[0].Msg
	t.Logf("REAL FINDING:\n%s", msg)
	for _, want := range []string{"npm", "test", "exit status", "fails"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("سبب الفشل ناقص (%q): %s", want, msg)
		}
	}
}

// z186: مشروع Node بيعمل: الفحص بيعدي، والأمر وكود الخروج بيتسجلوا.
func TestZ186PassingNodeTestPassesAndLogsTheCommand(t *testing.T) {
	if _, ok := toolPath("npm"); !ok {
		t.Skip("ENV-SKIP: npm مش منصب على الجهاز ده")
	}
	dir := t.TempDir()
	if err := writeFileForTest(dir, "package.json", `{"name":"y","version":"1.0.0","scripts":{"test":"node --test"}}`); err != nil {
		t.Fatal(err)
	}
	if err := writeFileForTest(dir, "ok.test.js", "const {test} = require('node:test');\nconst assert = require('node:assert');\ntest('ok', () => { assert.equal(1, 1); });\n"); err != nil {
		t.Fatal(err)
	}
	g := gateTests(dir, dirSourcesForTest(t, dir))
	if !g.Applicable || !g.Passed {
		t.Fatalf("مشروع سليم ماتقبلش: %+v", g)
	}
	t.Logf("REAL NOTE:\n%s", g.Note)
	if !strings.Contains(g.Note, "npm") || !strings.Contains(g.Note, "exit 0") {
		t.Fatalf("الأمر وكود الخروج مش متسجلين: %q", g.Note)
	}
}

// z186: مشروع Node من غير سكربت test: بيتقال صريح، ومش فشل.
func TestZ186MissingTestScriptIsSaidPlainlyNotFailed(t *testing.T) {
	dir := t.TempDir()
	if err := writeFileForTest(dir, "package.json", `{"name":"z","version":"1.0.0","scripts":{"start":"node index.js"}}`); err != nil {
		t.Fatal(err)
	}
	g := gateTests(dir, dirSourcesForTest(t, dir))
	if !g.Applicable {
		t.Fatalf("الفحص ماطبّقش: %+v", g)
	}
	if len(g.Findings) == 0 || !strings.Contains(g.Findings[0].Msg, "مفيش سكربت test") {
		t.Fatalf("مفيش سطر بيقول إن مفيش سكربت: %+v", g.Findings)
	}
	if !noTestsOnly(g) {
		t.Fatal("غياب السكربت اتحسب فشل حقيقي")
	}
}
