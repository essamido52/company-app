package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// The catalog has to name all twelve tools the item asked for, each with a real
// route and the input it needs, so nothing is "there" only in a note.
func TestEngToolsListsTwelveWithRealRoutes(t *testing.T) {
	g := testGW(t)
	list := g.engToolList()
	if len(list) != 12 {
		t.Fatalf("catalog has %d tools, want 12", len(list))
	}
	want := []string{"patterns", "secretscan", "structural", "depsaudit", "lintgate", "replay", "teamroles", "evals", "graph", "docslookup", "compress", "traces"}
	got := map[string]bool{}
	needs := map[string]bool{"": true, "project": true, "pattern": true, "symbol": true, "library": true, "text": true}
	for _, tool := range list {
		got[tool.ID] = true
		if tool.Ar == "" || tool.From == "" || tool.What == "" {
			t.Fatalf("%s: a tool with an empty name/from/what", tool.ID)
		}
		if !strings.HasPrefix(tool.Route, "/api/") {
			t.Fatalf("%s: route %q is not an api route", tool.ID, tool.Route)
		}
		if tool.Method != "GET" && tool.Method != "POST" {
			t.Fatalf("%s: method %q", tool.ID, tool.Method)
		}
		if !needs[tool.Needs] {
			t.Fatalf("%s: unknown needs %q", tool.ID, tool.Needs)
		}
		if tool.Needs != "" && tool.Hint == "" && tool.Needs != "project" {
			t.Fatalf("%s: needs %q but has no hint for the input", tool.ID, tool.Needs)
		}
		if tool.ReadyNote == "" {
			t.Fatalf("%s: no state line, the owner would see an empty cell", tool.ID)
		}
	}
	for _, id := range want {
		if !got[id] {
			t.Fatalf("missing %s from the catalog", id)
		}
	}
}

// Every route in the catalog must be in the manifest: a catalog that points at
// a route nobody serves is exactly the "covered on paper" case.
func TestEngToolsRoutesAreServed(t *testing.T) {
	g := testGW(t)
	b, err := os.ReadFile("routes_manifest.txt")
	if err != nil {
		t.Fatal(err)
	}
	manifest := strings.ReplaceAll(string(b), "\r\n", "\n") // the Windows checkout of this file has CRLF; match either way
	for _, tool := range g.engToolList() {
		if !strings.Contains(manifest, tool.Route+"\n") && !strings.HasSuffix(strings.TrimSpace(manifest), tool.Route) {
			t.Fatalf("%s: %s is not in routes_manifest.txt", tool.ID, tool.Route)
		}
	}
}

func TestEngToolsHandlerServesTheCatalog(t *testing.T) {
	g := testGW(t)
	mux := http.NewServeMux()
	g.regAPI(mux, "/api/d/eng-tools", g.handleEngTools)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	res, err := http.Get(srv.URL + "/api/d/eng-tools")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out struct {
		Tools []engTool `json:"tools"`
		Count int       `json:"count"`
		Ready int       `json:"ready"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Count != 12 || len(out.Tools) != 12 {
		t.Fatalf("count=%d len=%d, want 12", out.Count, len(out.Tools))
	}
	if out.Ready < 11 {
		t.Fatalf("ready=%d, want at least 11 (only docslookup is off by default)", out.Ready)
	}
}

// The state line has to follow the machine, not a fixed string: with no
// semgrep installed it says so, and with semgrep installed it says that.
func TestEngToolsStateFollowsInstalledBinaries(t *testing.T) {
	g := testGW(t)
	old := lookPathFn
	defer func() { lookPathFn = old }()
	lookPathFn = func(string) (string, error) { return "", os.ErrNotExist }
	note := ""
	for _, tool := range g.engToolList() {
		if tool.ID == "patterns" {
			note = tool.ReadyNote
		}
	}
	if !strings.Contains(note, "مش متثبت") {
		t.Fatalf("with semgrep missing the note says %q", note)
	}
	lookPathFn = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	for _, tool := range g.engToolList() {
		if tool.ID == "patterns" {
			note = tool.ReadyNote
		}
	}
	if !strings.Contains(note, "متثبت") || strings.Contains(note, "مش متثبت") {
		t.Fatalf("with semgrep installed the note says %q", note)
	}
}
