package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestForgottenHintsComeFromTheProjectFiles(t *testing.T) {
	d := t.TempDir()
	if got := forgottenInProject(d); len(got) != 0 {
		t.Fatalf("an empty project has nothing forgotten: %+v", got)
	}
	os.WriteFile(filepath.Join(d, "main.py"), []byte("import os\nkey = os.getenv('X')\n# TODO later\napi_key = \"abcdefghijklmnopqrstuvwx\"\n"), 0o644)
	ids := map[string]bool{}
	for _, it := range forgottenInProject(d) {
		ids[it.ID] = true
	}
	for _, want := range []string{"readme", "tests", "gitignore", "envexample", "secret", "todo", "spec"} {
		if !ids[want] {
			t.Errorf("missing hint %s: %v", want, ids)
		}
	}
	// fixing them removes the hints; node_modules is ignored
	os.MkdirAll(filepath.Join(d, "node_modules"), 0o755)
	os.WriteFile(filepath.Join(d, "node_modules", "x.js"), []byte("// TODO"), 0o644)
	os.WriteFile(filepath.Join(d, "main.py"), []byte("import os\nkey = os.getenv('X')\n"), 0o644)
	for _, f := range []string{"README.md", ".gitignore", ".env.example", "SPEC.md", "test_main.py"} {
		os.WriteFile(filepath.Join(d, f), []byte("x"), 0o644)
	}
	if got := forgottenInProject(d); len(got) != 0 {
		t.Fatalf("all fixed, nothing should remain: %+v", got)
	}
}

func TestForgottenRouteAndPageWiring(t *testing.T) {
	g := testGW(t)
	os.MkdirAll(g.projectDir("p1"), 0o755)
	os.WriteFile(filepath.Join(g.projectDir("p1"), "a.go"), []byte("package a\n"), 0o644)
	code, out := a63Call(t, g, (*Gateway).registerForgotten, "GET", "/api/project/forgotten?project=p1", "")
	if code != 200 || out["ok"] != true || len(out["items"].([]any)) == 0 {
		t.Fatalf("%d %v", code, out)
	}
	if code, _ = a63Call(t, g, (*Gateway).registerForgotten, "GET", "/api/project/forgotten?project=nope", ""); code != 404 {
		t.Fatalf("unknown project: %d", code)
	}
	if code, _ = a63Call(t, g, (*Gateway).registerForgotten, "GET", "/api/project/forgotten?project=../x", ""); code != 400 {
		t.Fatalf("bad name: %d", code)
	}
	b := []byte(readRepoText(t, "ui", "index.html"))
	if !strings.Contains(string(b), "/api/project/forgotten") {
		t.Fatal("the health card must call the route")
	}
}
