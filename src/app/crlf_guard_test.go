package app

// z235: الفئة كلها، مش ملف واحد.
//
// التستات اللي بتقرا ملف من الشجرة كانت بتفترض LF. على ويندوز جيت بيسحب الملفات
// CRLF، فأي مطابقة بتعدي على سطر جديد أو أي قص بالحرف بيفشل هناك من غير أي عيب
// في المنتج. الحارس ده بيفشل لو أي تست قرا ملف من الشجرة من غير ما يوحّد النهايات
// (readRepoText / mustRead / normalizeRepoText).

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRepoTestsNormaliseLineEndings(t *testing.T) {
	files, _ := filepath.Glob("*_test.go")
	var bad []string
	for _, f := range files {
		if f == "crlf_guard_test.go" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		lines := strings.Split(normalizeRepoText(string(b)), "\n")
		for i, ln := range lines {
			if !strings.Contains(ln, "os.ReadFile(") && !strings.Contains(ln, "ReadFile(filepath.Join(") {
				continue
			}
			repoPath := false
			for _, marker := range []string{`"..`, `"ui/`, `"scripts/`, `"docs/`, `"native`} {
				if strings.Contains(ln, marker) {
					repoPath = true
				}
			}
			if !repoPath {
				continue
			}
			end := i + 3
			if end > len(lines) {
				end = len(lines)
			}
			win := strings.Join(lines[i:end], "\n")
			if strings.Contains(win, "normalizeRepoText") || strings.Contains(win, "readRepoText") || strings.Contains(win, "mustRead") {
				continue
			}
			bad = append(bad, fmt.Sprintf("%s:%d", f, i+1))
		}
	}
	if len(bad) > 0 {
		t.Fatalf("تستات بتقرا من الشجرة من غير توحيد نهايات السطور (هتفشل على ويندوز):\n%s",
			strings.Join(bad, "\n"))
	}
}
