package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Mo's rule: discovery adds on top, it never replaces or removes working items.
// A refresh that returns fewer (or zero) models must keep every model we already have.
func TestRefreshModelsIsStrictlyAdditive(t *testing.T) {
	g := testGW(t)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		if calls == 1 {
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "model-a"}, {"id": "model-b"}}})
		} else {
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "model-b"}, {"id": "model-c"}}})
		}
	}))
	defer srv.Close()
	g.Providers = []Provider{{ID: "p1", Name: "P1", BaseURL: srv.URL, Enabled: true, FreeFilter: "all"}}
	g.Accounts = []Account{{ID: "a1", Provider: "p1", Label: "x", Key: "k", Enabled: true}}

	g.RefreshModels()
	got := g.Models["p1"]
	if len(got) != 2 {
		t.Fatalf("%v", got)
	}
	g.RefreshModels() // second list drops model-a and adds model-c
	got = g.Models["p1"]
	want := map[string]bool{"model-a": true, "model-b": true, "model-c": true}
	if len(got) != 3 {
		t.Fatalf("models must only ever grow: %v", got)
	}
	for _, m := range got {
		if !want[m] {
			t.Fatalf("unexpected %q in %v", m, got)
		}
	}
	if got[0] != "model-a" {
		t.Fatal("existing order must be kept, new models appended")
	}
}

// Known MCP add-ons survive a scan that no longer sees them.
func TestMCPKnownAdditive(t *testing.T) {
	g := testGW(t)
	good := mcpServer{Name: "good", Command: "x", Source: "mcp.json", Tools: []mcpTool{{Name: "t1"}}}
	g.mcpMergeKnown([]mcpServer{good})
	g.mcpMergeKnown([]mcpServer{}) // a later scan sees nothing: nothing may be removed
	g.mcp.mu.Lock()
	servers := g.mcp.Servers
	g.mcp.mu.Unlock()
	if len(servers) != 1 || servers[0].Name != "good" || len(servers[0].Tools) != 1 {
		t.Fatalf("%+v", servers)
	}
	if servers[0].Error == "" {
		t.Fatal("the kept server must say it was not in the last scan")
	}
	// the cache survives a restart
	g2, err := newGateway(g.P.Root)
	if err != nil {
		t.Fatal(err)
	}
	g2.mcpMergeKnown(nil)
	g2.mcp.mu.Lock()
	n := len(g2.mcp.Servers)
	g2.mcp.mu.Unlock()
	if n != 1 {
		t.Fatal("known add-ons must persist across restarts")
	}
}
