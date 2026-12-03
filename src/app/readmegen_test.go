package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStreamCReadmeFromGoProject(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module mycli\n\ngo 1.21\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "util_test.go"), []byte("package main\n"), 0o644)
	md, err := scGenReadme("mycli-proj", dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# mycli", "Go", "main.go", "go run .", "go test ./..."} {
		if !strings.Contains(md, want) {
			t.Fatalf("readme missing %q:\n%s", want, md)
		}
	}
}

func TestStreamCReadmeFromNodeProject(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"bot","scripts":{"start":"node index.js","test":"node --test"}}`), 0o644)
	os.WriteFile(filepath.Join(dir, "index.js"), []byte("console.log(1)\n"), 0o644)
	md, err := scGenReadme("botproj", dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# bot", "JavaScript", "npm install", "npm test"} {
		if !strings.Contains(md, want) {
			t.Fatalf("readme missing %q:\n%s", want, md)
		}
	}
}

func TestStreamCReadmeEmptyProject(t *testing.T) {
	if _, err := scGenReadme("empty", t.TempDir()); err == nil {
		t.Fatal("an empty folder must be reported, not described")
	}
}

func TestStreamCReadmeHandler(t *testing.T) {
	g := testGW(t)
	dir := scProject(t, g, "readproj", map[string]string{"main.go": "package main\n", "go.mod": "module readproj\n"})
	code, out := scPost(t, g, "/api/readme/gen", map[string]any{"project": "readproj", "write": true})
	if code != 200 || out["ok"] != true {
		t.Fatalf("gen: %d %v", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "README.md")); err != nil {
		t.Fatalf("README not written: %v", err)
	}
	code, out = scPost(t, g, "/api/readme/gen", map[string]any{"project": "readproj", "write": true})
	if code != 200 || out["hint"] == nil {
		t.Fatalf("second run should not overwrite: %d %v", code, out)
	}
}
