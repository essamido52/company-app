package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStreamCTemplatesApply(t *testing.T) {
	g := testGW(t)
	code, out := scGet(t, g, "/api/templates")
	if code != 200 {
		t.Fatalf("list code = %d", code)
	}
	if out["count"].(float64) < 3 {
		t.Fatalf("expected at least 3 templates: %v", out)
	}
	code, out = scPost(t, g, "/api/templates/apply", map[string]any{"template": "cli", "project": "cli-proj"})
	if code != 200 {
		t.Fatalf("apply code = %d, %v", code, out)
	}
	dir := filepath.Join(g.P.Root, "projects", "cli-proj")
	for _, f := range []string{"main.go", "main_test.go", "go.mod", "README.md"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Fatalf("template did not write %s: %v", f, err)
		}
	}
	if !strings.Contains(scRead(t, filepath.Join(dir, "go.mod")), "module cli") {
		t.Fatal("go.mod content wrong")
	}
}

func TestStreamCTemplatesNoOverwrite(t *testing.T) {
	g := testGW(t)
	dir := scProject(t, g, "keepme", map[string]string{"main.go": "// my own code\n"})
	writes, err := scApplyTemplate(dir, mustTemplate(t, "cli"))
	if err != nil {
		t.Fatal(err)
	}
	if scRead(t, filepath.Join(dir, "main.go")) != "// my own code\n" {
		t.Fatal("template overwrote an existing file")
	}
	kept := false
	for _, w := range writes {
		if w.Path == "main.go" && !w.Created {
			kept = true
		}
	}
	if !kept {
		t.Fatalf("existing file should be reported as kept: %+v", writes)
	}
}

func TestStreamCTemplatesUnknown(t *testing.T) {
	g := testGW(t)
	code, _ := scPost(t, g, "/api/templates/apply", map[string]any{"template": "nope", "project": "p"})
	if code != 400 {
		t.Fatalf("unknown template should be refused, code = %d", code)
	}
}

func mustTemplate(t *testing.T, id string) scTemplate {
	t.Helper()
	tpl, ok := scFindTemplate(id)
	if !ok {
		t.Fatalf("template %s missing", id)
	}
	return tpl
}
