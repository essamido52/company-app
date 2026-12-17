package app

// The MCP card writes servers itself: the owner never edits config files.
// These tests drive the two endpoints the interface calls.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type ownMCPConfig struct {
	Servers map[string]struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	} `json:"mcpServers"`
}

func readOwnConfig(t *testing.T, g *Gateway) ownMCPConfig {
	t.Helper()
	var doc ownMCPConfig
	b, err := os.ReadFile(filepath.Join(g.P.Config(), "mcp.json"))
	if err != nil {
		t.Fatalf("the add must write config/mcp.json: %v", err)
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("config is not valid JSON: %v\n%s", err, b)
	}
	return doc
}

func TestMCPAddAndDeleteFromInterface(t *testing.T) {
	g := testGW(t)
	// a command that never answers: saved, and the card is told it did not reply
	w := call(g, "/api/mcp/add", map[string]any{"name": "docs", "command": mcpTouchCmd, "args": "-y some-server", "confirm": true})
	if w.Code != 200 {
		t.Fatalf("add: %d %s", w.Code, w.Body)
	}
	var res map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res["ok"] != true || res["saved"] != true {
		t.Fatalf("add: %s", w.Body)
	}
	if s, _ := res["warning"].(string); s == "" {
		t.Fatalf("a server that never answered must say so, not pretend it works: %s", w.Body)
	}
	doc := readOwnConfig(t, g)
	d, ok := doc.Servers["docs"]
	if !ok || d.Command != mcpTouchCmd || len(d.Args) != 2 {
		t.Fatalf("config entry wrong: %+v", doc.Servers)
	}
	// delete takes it out again
	w = call(g, "/api/mcp/delete", map[string]any{"name": "docs"})
	if w.Code != 200 || !strings.Contains(strings.ReplaceAll(w.Body.String(), " ", ""), `"ok":true`) {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	doc = readOwnConfig(t, g)
	if _, still := doc.Servers["docs"]; still {
		t.Fatal("the server is still in config after delete")
	}
	// a server we never added says where it comes from instead of pretending
	w = call(g, "/api/mcp/delete", map[string]any{"name": "nope"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), "أداة تانية") {
		t.Fatalf("deleting an unknown server: %d %s", w.Code, w.Body)
	}
	// bad names and empty commands are refused with a hint, never written
	for _, bad := range []map[string]any{
		{"name": "a b", "command": "npx"},
		{"name": "ok", "command": ""},
	} {
		w = call(g, "/api/mcp/add", bad)
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"ok":false`) && !strings.Contains(w.Body.String(), `"ok": false`) {
			t.Fatalf("bad add %v: %d %s", bad, w.Code, w.Body)
		}
	}
}

// A real stdio server added through the endpoint must come back with its tools,
// which is exactly what the card shows after saving.
func TestMCPAddShowsToolsOfARealServer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ENV-SKIP: the helper is started through sh here")
	}
	g := testGW(t)
	// sh runs the test binary as a tiny MCP server (see TestMCPHelperProcess)
	w := call(g, "/api/mcp/add", map[string]any{
		"name":    "helper",
		"command": "sh",
		"args":    []any{"-c", "GO_MCP_HELPER=1 exec \"$0\" -test.run=TestMCPHelperProcess", os.Args[0]},
		"confirm": true,
	})
	if w.Code != 200 {
		t.Fatalf("add: %d %s", w.Code, w.Body)
	}
	var res struct {
		OK      bool      `json:"ok"`
		Warning string    `json:"warning"`
		Tools   []mcpTool `json:"tools"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if !res.OK {
		t.Fatalf("add refused: %s", w.Body)
	}
	if len(res.Tools) == 0 || res.Tools[0].Name != "search" {
		t.Fatalf("the added server's tools did not come back: %s", w.Body)
	}
	// and the running app lists it, so the card shows it after the save
	g.mcp.mu.Lock()
	listed := false
	for _, s := range g.mcp.Servers {
		if s.Name == "helper" && len(s.Tools) > 0 {
			listed = true
		}
	}
	g.mcp.mu.Unlock()
	if !listed {
		t.Fatal("the added server is not in the list the card renders")
	}
	// removing it takes it off the list too
	if w := call(g, "/api/mcp/delete", map[string]any{"name": "helper"}); w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	g.mcp.mu.Lock()
	still := false
	for _, s := range g.mcp.Servers {
		if s.Name == "helper" {
			still = true
		}
	}
	g.mcp.mu.Unlock()
	if still {
		t.Fatal("the removed server is still on the list")
	}
}
