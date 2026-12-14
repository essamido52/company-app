package app

// z238: الفحص السريع بيتخطى ملفات _test.go، فلازم الفحوصات الكاملة هي اللي تمسكهم.
// التست ده بيثبت إن ملف تست فيه خطأ نحوي بيخلي بوابة lint تفشل بصوت عالي، مش تتخطاه.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBrokenTestFileFailsTheFullGatesLoudly(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module probe\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package probe\n\nfunc Add(a, b int) int { return a + b }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// خطأ نحوي في ملف تست: قوس ناقص
	if err := os.WriteFile(filepath.Join(dir, "main_test.go"), []byte("package probe\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(1, 2) != 3 {\n\t\tt.Fatal(\"bad\")\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rs, err := RunGates(dir)
	if err != nil {
		t.Fatalf("الفحوصات نفسها وقعت: %v", err)
	}
	found := false
	for _, r := range rs {
		if r.ID != "lint" {
			continue
		}
		if !r.Applicable {
			t.Fatalf("بوابة lint اتخطت (%s) — يبقى خطأ التست مش هيتمسك", r.Note)
		}
		found = true
		if r.Passed {
			t.Fatalf("بوابة lint عدّت وفيه ملف تست مش سليم")
		}
		msg := ""
		for _, f := range r.Findings {
			msg += f.Msg + " "
		}
		if !strings.Contains(msg, "go vet") {
			t.Fatalf("السبب مش من go vet: %s", msg)
		}
	}
	if !found {
		t.Fatal("مفيش بوابة lint في نتايج الفحص")
	}
}
