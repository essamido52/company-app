package app

// z237: الفحص الرخيص بيمسك الخطأ النحوي قبل أي أداة، ومايقولش حاجة على ملف سليم.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestQuickSyntaxProblemCatchesBrokenGoBeforeAnyTool(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.go")
	if err := os.WriteFile(good, []byte("package x\n\nfunc A() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "bad.go")
	if err := os.WriteFile(bad, []byte("package x\n\nfunc B() int { return 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if why := quickSyntaxProblem(dir, []writtenFile{{Path: "good.go"}}); why != "" {
		t.Fatalf("ملف سليم اتقال عليه مش سليم: %s", why)
	}
	why := quickSyntaxProblem(dir, []writtenFile{{Path: "good.go"}, {Path: "bad.go"}})
	if why == "" {
		t.Fatal("خطأ نحوي واضح عدّى من غير ما يتمسك")
	}
	if !strings.Contains(why, "bad.go") {
		t.Fatalf("السبب مش بيقول الملف: %s", why)
	}
	// ملف مش Go مش شغل الفحص ده
	if why := quickSyntaxProblem(dir, []writtenFile{{Path: "notes.txt"}}); why != "" {
		t.Fatalf("الفحص اشتغل على ملف مش Go: %s", why)
	}
	// ملف مش موجود مايكسرش الفحص
	if why := quickSyntaxProblem(dir, []writtenFile{{Path: "missing.go"}}); why != "" {
		t.Fatalf("ملف مش موجود وقف الفحص: %s", why)
	}
}
