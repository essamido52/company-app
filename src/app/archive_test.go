package app

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestStreamD_Archive(t *testing.T) {
	g := sdTestGW(t)
	d := sdNewProject(t, g, "ar")
	sdWriteFile(t, d, "a.go", "package a")
	sdWriteFile(t, d, "sub/b.txt", "hello")
	sdWriteFile(t, d, "node_modules/x.js", "skip")
	m := sdMux(g)
	c, o := sdDo(t, m, "POST", "/api/d/archives/create", map[string]any{"project": "ar"})
	if c != 200 || o["files"] != float64(2) || o["deleted_anything"] != false {
		t.Fatalf("%d %v", c, o)
	}
	zr, err := zip.OpenReader(filepath.Join(g.P.Data(), "archives", o["archive"].(string)))
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	if !names["a.go"] || !names["sub/b.txt"] || len(names) != 2 {
		t.Fatalf("%v", names)
	}
	for _, f := range []string{"a.go", "sub/b.txt", "node_modules/x.js"} {
		if _, err := os.Stat(filepath.Join(d, f)); err != nil {
			t.Fatalf("project file %s was touched", f)
		}
	}
	if _, o := sdDo(t, m, "GET", "/api/d/archives", nil); len(o["archives"].([]any)) != 1 {
		t.Fatal("list")
	}
	if c, _ := sdDo(t, m, "POST", "/api/d/archives/create", map[string]any{"project": "nope"}); c != 404 {
		t.Fatal("missing")
	}
}
