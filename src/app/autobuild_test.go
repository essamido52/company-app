package app

// 100: the auto build step from the old program. It must really call a compiler on
// the project folder, report the compiler's own words, and say honestly when there
// is nothing in the project it knows how to build.

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildProject(t *testing.T, g *Gateway, name string, files map[string]string) string {
	t.Helper()
	root := filepath.Join(g.P.Root, "projects", name)
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestAutoBuildCompilesGoProject(t *testing.T) {
	g := testGW(t)
	buildProject(t, g, "ab", map[string]string{
		"go.mod":  "module ab\n\ngo 1.22\n",
		"main.go": "package main\n\nfunc main() { println(\"hi\") }\n",
	})
	out := g.autoBuildNow("ab")
	if !out.OK || out.Kind != "go" || out.Cmd != "go build ./..." || out.Ms < 0 {
		t.Fatalf("a valid Go project must build: %+v", out)
	}
	if out.Project != "ab" || out.At == "" {
		t.Fatalf("the result must name the project and when it ran: %+v", out)
	}
	// the result is kept so the panel can show it without rebuilding
	buildMu.Lock()
	last, has := lastBuild["ab"]
	buildMu.Unlock()
	if !has || !last.OK {
		t.Fatalf("the last build must be remembered, got %+v", last)
	}
}

func TestAutoBuildReportsRealCompilerError(t *testing.T) {
	g := testGW(t)
	buildProject(t, g, "bad", map[string]string{
		"go.mod":  "module bad\n\ngo 1.22\n",
		"main.go": "package main\n\nfunc main() { this is not go }\n",
	})
	out := g.autoBuildNow("bad")
	if out.OK {
		t.Fatalf("a broken project must not report success: %+v", out)
	}
	if !strings.Contains(out.Output, "syntax error") && !strings.Contains(out.Output, "main.go") {
		t.Fatalf("the compiler's own words must come back, got %q", out.Output)
	}
}

func TestAutoBuildSaysWhenNothingToBuild(t *testing.T) {
	g := testGW(t)
	buildProject(t, g, "empty", map[string]string{"notes.txt": "hello"})
	out := g.autoBuildNow("empty")
	if out.OK || out.Kind != "" || !strings.Contains(out.Note, "مفيش حاجة") {
		t.Fatalf("an unknown project type must say so, got %+v", out)
	}
}

func TestAutoBuildHandlerAndToggle(t *testing.T) {
	g := testGW(t)
	buildProject(t, g, "ab2", map[string]string{
		"go.mod":  "module ab2\n\ngo 1.22\n",
		"main.go": "package main\n\nfunc main() {}\n",
	})
	w := call(g, "/api/project/autobuild", map[string]any{"project": "ab2"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), "\"ok\":true") {
		t.Fatalf("the build route failed: %d %s", w.Code, w.Body.String())
	}
	// the toggle is a setting, and it is on by default
	if !g.getSettings().AutoBuild {
		t.Fatal("auto build must be on by default")
	}
	w = call(g, "/api/project/autobuild", map[string]any{"enabled": false})
	if w.Code != 200 || g.getSettings().AutoBuild {
		t.Fatalf("turning it off must stick: %d %s", w.Code, w.Body.String())
	}
	r := localReq("GET", "http://127.0.0.1/api/project/autobuild?project=ab2", nil)
	r.Header.Set("X-Owner-Token", g.ownerToken)
	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, r)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "\"has\":true") || !strings.Contains(rec.Body.String(), "\"enabled\":false") {
		t.Fatalf("the panel read must return the last build and the toggle: %d %s", rec.Code, rec.Body.String())
	}
}
