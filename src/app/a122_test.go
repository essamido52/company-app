package app

// 122: the hallucination detector. It does not judge whether a sentence is true;
// it takes the concrete claims an answer makes about a project and looks each one
// up in the real tree. These tests build a real project folder on disk and check
// that an invented file, route, symbol or module is named as invented, while the
// real ones pass.

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func hallProject(t *testing.T, g *Gateway, name string) {
	t.Helper()
	root := filepath.Join(g.P.Root, "projects", name)
	if err := os.MkdirAll(filepath.Join(root, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("app/router.go", "package app\n\nfunc clampStepTokens(n int) int { return n }\n")
	write("app/routes_manifest.txt", "/api/feedback\n/api/plan/estimate\n")
	write("go.mod", "module demo\n\ngo 1.22\n\nrequire github.com/real/dep v1.0.0\n")
}

func claimsOf(t *testing.T, g *Gateway, text, project string) map[string]hallClaim {
	t.Helper()
	w := call(g, "/api/check/halluc", map[string]any{"text": text, "project": project})
	if w.Code != 200 {
		t.Fatalf("hallucination check failed: %d %s", w.Code, w.Body.String())
	}
	var out struct {
		Claims []hallClaim `json:"claims"`
		Found  int         `json:"found"`
		Miss   int         `json:"missing"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("bad response: %v", err)
	}
	m := map[string]hallClaim{}
	for _, c := range out.Claims {
		m[c.Kind+":"+c.Value] = c
	}
	if out.Found+out.Miss != len(out.Claims) {
		t.Fatalf("the counts must match the list: found=%d missing=%d list=%d", out.Found, out.Miss, len(out.Claims))
	}
	return m
}

func TestHallucinationCheckNamesInventedClaims(t *testing.T) {
	g := testGW(t)
	hallProject(t, g, "demo")
	text := "عدلت `app/router.go` وفيه `clampStepTokens`، وبعت على /api/feedback. " +
		"ولسه محتاجين `app/ghost.go` وفيه `phantomFunc`، والمسار /api/nope/what. " +
		"وضفت حزمة github.com/real/dep وجربت github.com/ghost/pkg."
	m := claimsOf(t, g, text, "demo")

	if c, ok := m["file:app/router.go"]; !ok || !c.OK {
		t.Fatalf("a real file must pass, got %+v", c)
	}
	if c, ok := m["file:app/ghost.go"]; !ok || c.OK {
		t.Fatalf("an invented file must be flagged, got %+v", c)
	}
	if c, ok := m["route:/api/feedback"]; !ok || !c.OK {
		t.Fatalf("a registered route must pass, got %+v", c)
	}
	if c, ok := m["route:/api/nope/what"]; !ok || c.OK {
		t.Fatalf("an invented route must be flagged, got %+v", c)
	}
	if c, ok := m["symbol:clampStepTokens"]; !ok || !c.OK {
		t.Fatalf("a symbol that exists in the tree must pass, got %+v", c)
	}
	if c, ok := m["symbol:phantomFunc"]; !ok || c.OK {
		t.Fatalf("an invented symbol must be flagged, got %+v", c)
	}
	if c, ok := m["import:github.com/real/dep"]; !ok || !c.OK {
		t.Fatalf("a module declared in go.mod must pass, got %+v", c)
	}
	if c, ok := m["import:github.com/ghost/pkg"]; !ok || c.OK {
		t.Fatalf("a module missing from go.mod must be flagged, got %+v", c)
	}
}

// A file named without its folder still resolves, and a bare file name that is
// nowhere in the tree is flagged: the detector matches the real tree, not a list.
func TestHallucinationCheckFileWithoutFolder(t *testing.T) {
	g := testGW(t)
	hallProject(t, g, "demo")
	m := claimsOf(t, g, "شفت router.go وغيرت missing.go", "demo")
	if c, ok := m["file:router.go"]; !ok || !c.OK {
		t.Fatalf("router.go resolves to app/router.go, got %+v", c)
	}
	if c, ok := m["file:missing.go"]; !ok || c.OK {
		t.Fatalf("missing.go is nowhere in the project, got %+v", c)
	}
}

// With no project open there is nothing to compare against, and the app says so
// instead of inventing verdicts.
func TestHallucinationCheckWithoutProject(t *testing.T) {
	g := testGW(t)
	w := call(g, "/api/check/halluc", map[string]any{"text": "شفت `app/ghost.go`"})
	if w.Code != 200 {
		t.Fatalf("check without a project should still answer: %d", w.Code)
	}
	var out struct {
		Claims []hallClaim `json:"claims"`
		Note   string      `json:"note"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Claims) != 0 {
		t.Fatalf("no project means no verdicts, got %+v", out.Claims)
	}
	if !strings.Contains(out.Note, "مفيش مشروع") {
		t.Fatalf("the note must say a project is needed, got %q", out.Note)
	}
}

// The check is a POST-only action, like the source check next to it.
func TestHallucinationCheckIsPostOnly(t *testing.T) {
	g := testGW(t)
	r := localReq("GET", "http://127.0.0.1/api/check/halluc", nil)
	r.Header.Set("X-Owner-Token", g.ownerToken)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 405 {
		t.Fatalf("GET must be refused, got %d", w.Code)
	}
}
