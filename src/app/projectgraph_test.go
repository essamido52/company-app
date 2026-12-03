package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func pgWrite(t *testing.T, root string, files map[string]string) {
	for n, c := range files {
		p := filepath.Join(root, n)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStreamEProjectGraph(t *testing.T) {
	root := t.TempDir()
	pgWrite(t, root, map[string]string{
		"a.go":              "package x\nfunc Top(){ Mid() }\n",
		"b.go":              "package x\nfunc Mid(){ Leaf() }\ntype Thing struct{}\n",
		"c.go":              "package x\nfunc Leaf(){}\n",
		"d.go":              "package x\nfunc Lonely(){}\n",
		"tool.py":           "def run():\n    helper()\ndef helper():\n    pass\n",
		"node_modules/z.js": "function Top(){}",
	})
	pg, err := buildProjectGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	r := pg.Search("Mid", 1)
	if len(r.Start) != 1 || strings.Join(r.Files, ",") != "b.go,a.go,c.go" {
		t.Fatalf("depth1: %+v", r)
	}
	r = pg.Search("Top", 2)
	has := map[string]bool{}
	for _, f := range r.Files {
		has[f] = true
	}
	if !has["c.go"] || has["d.go"] || has["node_modules/z.js"] {
		t.Fatalf("depth2: %+v", r.Files)
	}
	if r := pg.Search("run", 1); !strings.Contains(strings.Join(r.Files, ","), "tool.py") || len(r.Related) != 1 {
		t.Fatalf("py: %+v", r)
	}
	if r := pg.Search("Nope", 2); len(r.Start) != 0 || len(r.Files) != 0 {
		t.Fatal("unknown")
	}
}

func TestStreamEProjectGraphHTTP(t *testing.T) {
	g := testGW(t)
	pgWrite(t, filepath.Join(g.P.Root, "projects", "demo"), map[string]string{"a.go": "package x\nfunc A(){ B() }\nfunc B(){}\n"})
	mux := http.NewServeMux()
	g.registerStreamE(mux)
	get := func(u string) (int, string) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", u, nil))
		return rec.Code, rec.Body.String()
	}
	if c, b := get("/api/graph?project=demo&q=A"); c != 200 || !strings.Contains(b, `"a.go"`) {
		t.Fatal(c, b)
	}
	if c, _ := get("/api/graph?project=..%2Fx&q=A"); c != 400 {
		t.Fatal("traversal", c)
	}
	if c, _ := get("/api/graph?project=missing&q=A"); c != 404 {
		t.Fatal(c)
	}
}
