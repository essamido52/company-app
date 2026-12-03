package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// fakeRemoteMCP answers streamable-HTTP MCP with a session id and two tools.
func fakeRemoteMCP(t *testing.T, sse bool) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		json.NewDecoder(r.Body).Decode(&m)
		method, _ := m["method"].(string)
		if strings.HasPrefix(method, "notifications/") {
			w.WriteHeader(202)
			return
		}
		w.Header().Set("Mcp-Session-Id", "sess-1")
		var result any
		if method == "initialize" {
			result = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{}}
		} else {
			result = map[string]any{"tools": []mcpTool{{Name: "search", Desc: "search docs"}, {Name: "read"}}}
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "result": result})
		if sse {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "event: message\ndata: %s\n\n", b)
		} else {
			w.Header().Set("Content-Type", "application/json")
			w.Write(b)
		}
	}))
}

func TestMCPRemoteQueryJSONAndSSE(t *testing.T) {
	for _, sse := range []bool{false, true} {
		srv := fakeRemoteMCP(t, sse)
		tools, err := mcpRemoteQuery(srv.URL)
		srv.Close()
		if err != nil || len(tools) != 2 || tools[0].Name != "search" {
			t.Fatalf("sse=%v tools=%+v err=%v", sse, tools, err)
		}
	}
}

// Safety: plain-http remote MCP endpoints are refused (only https, plus local test hosts).
func TestMCPRemoteQueryRefusesPlainHTTP(t *testing.T) {
	if _, err := mcpRemoteQuery("http://example.com/mcp"); err == nil {
		t.Fatal("plain http must be refused")
	}
}

// Discovery is strictly additive: a scout pass that fails keeps the servers that worked before.
func TestScoutPassKeepsLastGoodOnFailure(t *testing.T) {
	g := testGW(t)
	good := fakeRemoteMCP(t, false)
	defer good.Close()
	old := vettedRemoteMCP
	defer func() { vettedRemoteMCP = old }()
	vettedRemoteMCP = []remoteMCPDef{{Name: "Good", URL: good.URL, Desc: "x"}}
	g.scoutPass()
	if got := g.scoutRemote(); len(got) != 1 || got[0].Error != "" || len(got[0].Tools) != 2 {
		t.Fatalf("%+v", got)
	}
	// the endpoint dies: the next pass must keep the last-good entry, marked unavailable
	vettedRemoteMCP = []remoteMCPDef{{Name: "Good", URL: "http://127.0.0.1:1/mcp", Desc: "x"}}
	g.scoutPass()
	got := g.scoutRemote()
	if len(got) != 1 || len(got[0].Tools) != 2 {
		t.Fatalf("a failed pass must not remove a working add-on: %+v", got)
	}
	if got[0].Error == "" {
		t.Fatal("the kept entry must say it missed the last pass")
	}
	// and it survives a restart through the cache file
	g2, err := newTestGateway(t, g.P.Root)
	if err != nil {
		t.Fatal(err)
	}
	if r := g2.scoutRemote(); len(r) != 1 || r[0].Name != "Good" {
		t.Fatalf("scout cache must persist: %+v", r)
	}
}

// TestProbeLocalServicesFoundVsNot: a live service must show up=true and a dead port up=false,
// within the hard per-service timeout even when a port swallows connections.
func TestProbeLocalServicesFoundVsNot(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	defer up.Close()
	port, _ := strconv.Atoi(strings.Split(up.URL, ":")[2])
	res := probeLocalServices([]localServiceProbe{
		{"fake-up", port, "/v1/models"},
		{"fake-down", 1, "/health"}, // port 1: nothing listens there
	})
	if !res[0].Up {
		t.Fatal("an answering service (even 401) must count as found")
	}
	if res[1].Up {
		t.Fatal("a dead port must count as not found")
	}
}

// TestDiscoverExtensions: installed editor extensions are listed by name, version stripped.
func TestDiscoverExtensions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", home)
	}
	dir := filepath.Join(home, ".vscode", "extensions", "pub.cool-ext-1.2.3")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	exts := discoverExtensions()
	if len(exts) != 1 || exts[0] != "pub.cool-ext" {
		t.Fatalf("extensions: %v", exts)
	}
}
