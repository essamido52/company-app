package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 197: علامة النهاية لما الموديل يلزقها بالكلام اللي بعدها، السطر ده مايتكتبش جوه
// الملف. كان بيطلع «=== END===assistant to=final» جوه الكود عند سطر 63 وSyntaxError.
func TestZ197GluedEndMarkerIsCut(t *testing.T) {
	cases := []string{
		"=== FILE: a.go ===\npackage a\n\nfunc A() int { return 1 }\n=== END===assistant to=final",
		"=== FILE: a.go ===\npackage a\n\nfunc A() int { return 1 }\n=== END ===assistant to=final",
		"=== FILE: a.go ===\npackage a\n\nfunc A() int { return 1 }\n=== END\n\nكلام بعد الملف",
		"=== FILE: a.go ===\npackage a\n\nfunc A() int { return 1 }\n  === END ===   ",
	}
	for i, in := range cases {
		files := parseFiles(in)
		if len(files) != 1 {
			t.Fatalf("حالة %d: عدد الملفات %d بدل 1", i, len(files))
		}
		got := files[0].Content
		if strings.Contains(got, "END") || strings.Contains(got, "assistant") || strings.Contains(got, "كلام بعد") {
			t.Fatalf("حالة %d: علامة النهاية أو الكلام اللي بعدها اتكتب جوه الملف: %q", i, got)
		}
		if !strings.Contains(got, "func A() int") {
			t.Fatalf("حالة %d: المحتوى نفسه ضاع: %q", i, got)
		}
	}
	// الحالة العادية لسه شغالة، وأكتر من ملف في رد واحد لسه شغال
	two := parseFiles("=== FILE: a.go ===\npackage a\n=== END ===\n=== FILE: b.go ===\npackage a\n=== END ===\n")
	if len(two) != 2 || two[0].Path != "a.go" || two[1].Path != "b.go" {
		t.Fatalf("رد فيه ملفين اتفك غلط: %+v", two)
	}
}

// 197: البرومبت بيقول صريح إن جدول الاختبار بيتوقع نجاح لكل حالاته، والحالات
// الفاشلة في تست منفصل، وإن الاستيراد من المسار الموجود فعلًا.
func TestZ197PromptRulesForTestsAndImports(t *testing.T) {
	for _, want := range []string{
		"جدول الاختبار (table-driven) بيتوقع نجاح لكل حالاته",
		"تست منفصل بيتأكد إن الفشل حصل",
		"require('../src/server.js')",
		"ماتخترعش مسار",
	} {
		if !strings.Contains(builderSystem, want) {
			t.Fatalf("قاعدة ناقصة من البرومبت: %q", want)
		}
	}
}

// 197: قايمة المسارات اللي بتتحط في البرومبت لازم تكون مسارات حقيقية في المشروع،
// عشان الموديل يستورد من src/server.js بدل ../server.
func TestZ197ProjectPathHintListsRealPaths(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "test"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "server.js"), []byte("module.exports = {};\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "test", "health.test.js"), []byte("// test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hint := projectPathHint(dir)
	if !strings.Contains(hint, "src/server.js") {
		t.Fatalf("المسار الحقيقي مش في البرومبت: %q", hint)
	}
	if strings.Contains(hint, "../server") {
		t.Fatalf("البرومبت بيقترح مسار مخترع: %q", hint)
	}
	if empty := projectPathHint(t.TempDir()); empty != "" {
		t.Fatalf("مشروع مفيهوش كود طلّع قايمة مسارات: %q", empty)
	}
}

// 197: فشل الفحص النهائي بيطبع الأمر وكود الخروج وأول أسطر المخرج، مش كلمة «فشل» بس.
func TestZ197FinalCheckLineCarriesCommandAndExit(t *testing.T) {
	r := GateResult{ID: "tests", Name: "go test", Applicable: true, Passed: false,
		Findings: []Finding{{Msg: failText("go test ./...", "--- FAIL: TestHealth\nstatus = 500, want 200", errors.New("exit status 1"))}}}
	kind, line := finalCheckLine(r)
	if kind != "error" {
		t.Fatalf("الفشل مش متسجل كخطأ: %q", kind)
	}
	for _, want := range []string{"go test", "go test ./...", "exit status 1", "status = 500"} {
		if !strings.Contains(line, want) {
			t.Fatalf("السطر النهائي ناقص %q: %q", want, line)
		}
	}
	// الفحص اللي عدّى واللي مش منطبق مايتحولوش لخطأ
	if k, l := finalCheckLine(GateResult{Name: "build", Applicable: true, Passed: true}); k != "info" || !strings.Contains(l, "عدّى") {
		t.Fatalf("الفحص الناجح اتكتب غلط: %q %q", k, l)
	}
	if k, l := finalCheckLine(GateResult{Name: "x", Applicable: false}); k != "info" || l != "" {
		t.Fatalf("فحص مش منطبق طلّع سطر: %q %q", k, l)
	}
}
