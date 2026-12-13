package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 200: قايمة الدوال الحقيقية بتتبني من الشجرة، وفيها اسم المعالج اللي main.go بيعرّفه،
// ومعاها المنع الصريح من تعريف نسخة.
func TestZ200FuncListComesFromTheTree(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module p\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mainGo := `package main

import "net/http"

func healthHandler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func checkStatus(got, want int) error { return nil }

func main() {
	http.HandleFunc("/health", healthHandler)
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(mainGo), 0o644); err != nil {
		t.Fatal(err)
	}
	// دوال ملف التست مايصحّش تتحسب كأنها كود المشروع
	testGo := `package main

func TestHealthHandler(t *testing.T) { fakeHealthHandler(nil, nil) }

func fakeHealthHandler(w http.ResponseWriter, r *http.Request) {}
`
	if err := os.WriteFile(filepath.Join(dir, "main_test.go"), []byte(testGo), 0o644); err != nil {
		t.Fatal(err)
	}
	hint := projectFuncHint(dir)
	if !strings.Contains(hint, "healthHandler") || !strings.Contains(hint, "main.go") {
		t.Fatalf("اسم الدالة الحقيقية مش في القايمة: %q", hint)
	}
	if !strings.Contains(hint, "checkStatus") {
		t.Fatalf("دوال تانية ناقصة: %q", hint)
	}
	if strings.Contains(hint, "fakeHealthHandler") {
		t.Fatalf("دوال ملف التست دخلت القايمة: %q", hint)
	}
	if !strings.Contains(hint, "ممنوع تعرّف handler") || !strings.Contains(hint, "ممنوع تعيد تعريف أي دالة موجودة") {
		t.Fatalf("المنع مش في القايمة: %q", hint)
	}
	if empty := projectFuncHint(t.TempDir()); empty != "" {
		t.Fatalf("مشروع من غير Go طلّع قايمة: %q", empty)
	}
}

// 200: المثال الصح وقاعدة Node (مفيش listen وقت الاستيراد) لازم يكونوا في البرومبت.
func TestZ200PromptHasGoodPatternAndNodeListenRule(t *testing.T) {
	for _, want := range []string{
		"func checkStatus(got, want int) error",
		"if err := checkStatus(503, 200); err == nil",
		"ملف السيرفر يصدّر createServer",
		"require.main === module",
		"EADDRINUSE",
	} {
		if !strings.Contains(builderSystem, want) {
			t.Fatalf("ناقص من البرومبت: %q", want)
		}
	}
}
