package app

// A47 was "covered" in the requirements table by three tests that did not exist in the
// tree: the matrix only checked that the names appeared in a test run, and a stale run
// file can make a missing test look covered. This walks every reference in
// docs/requirements.tsv and fails when the thing it names is not in the source, so a
// requirement can never be covered on paper only.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRequirementRefsResolveToRealChecks(t *testing.T) {
	tsv := []byte(readRepoText(t, "..", "..", "docs", "requirements.tsv"))
	goTests := map[string]bool{}
	files, _ := filepath.Glob(filepath.Join("..", "app", "*_test.go"))
	cmdTests, _ := filepath.Glob(filepath.Join("..", "cmd", "*", "*_test.go"))
	for _, f := range append(files, cmdTests...) {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(normalizeRepoText(string(b)), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "func Test") {
				if i := strings.Index(line, "("); i > 5 {
					goTests[line[5:i]] = true
				}
			}
		}
	}
	other := ""
	// 206: فحوص الواجهة النيتف بقت بتحمل معرّفات المتطلبات (زي N-a99-ratings) في
	// native/tests/*.py، فلازم تتقرا مع نفس الفحص بالحرف — مفيش شرط اتغيّر.
	for _, pat := range []string{filepath.Join("..", "cmd", "e2e", "*.go"), filepath.Join("..", "scripts", "*.mjs"), filepath.Join("..", "native", "tests", "*.py")} {
		fs, _ := filepath.Glob(pat)
		for _, f := range fs {
			if b, err := os.ReadFile(f); err == nil {
				other += normalizeRepoText(string(b))
			}
		}
	}
	var missing []string
	refs := 0
	for _, line := range strings.Split(normalizeRepoText(string(tsv)), "\n") {
		parts := strings.Split(line, "\t")
		if len(parts) < 5 || strings.HasPrefix(parts[0], "#") {
			continue
		}
		for _, ref := range strings.Split(parts[4], ";") {
			ref = strings.TrimSpace(ref)
			if ref == "" {
				continue
			}
			refs++
			switch {
			case strings.HasPrefix(ref, "go:"):
				if !goTests[strings.TrimPrefix(ref, "go:")] {
					missing = append(missing, parts[0]+" -> "+ref+" (no such test in the tree)")
				}
			case strings.HasPrefix(ref, "e2e:"), strings.HasPrefix(ref, "browser:"):
				name := ref[strings.Index(ref, ":")+1:]
				if !strings.Contains(other, name) {
					missing = append(missing, parts[0]+" -> "+ref+" (no such check)")
				}
			}
		}
	}
	if refs < 300 {
		t.Fatalf("the table was not read: only %d references found", refs)
	}
	if len(missing) > 0 {
		t.Fatalf("%d requirement references name something that is not in the tree:\n%s",
			len(missing), strings.Join(missing, "\n"))
	}
}
