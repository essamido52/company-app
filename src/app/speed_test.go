package app

// The home page must never wait on a slow server or a slow probe. These tests
// measure that: servers are asked at the same time, a server that did not change
// is not asked again, and /api/env answers from cache while it refreshes.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// slowMCPConfig writes n servers that each sleep before answering.
func slowMCPConfig(t *testing.T, g *Gateway, n int, sleep string) {
	t.Helper()
	servers := map[string]any{}
	for i := 0; i < n; i++ {
		name := "slow" + string(rune('a'+i))
		servers[name] = map[string]any{
			"command": "sh",
			"args":    []string{"-c", "sleep " + sleep + "; GO_MCP_HELPER=1 exec \"$0\" -test.run=TestMCPHelperProcess", os.Args[0]},
		}
	}
	doc := map[string]any{"mcpServers": servers}
	b, _ := json.MarshalIndent(doc, "", "  ")
	if err := os.MkdirAll(g.P.Config(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(g.P.Config(), "mcp.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMCPServersProbedInParallel(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ENV-SKIP: the helper is started through sh here")
	}
	g := testGW(t)
	const n = 3
	slowMCPConfig(t, g, n, "0.5")
	for i := 0; i < n; i++ { // the owner turned them on: discovery alone never runs a server
		g.mcpRecordConsent("slow"+string(rune('a'+i)), "sh",
			[]string{"-c", "sleep 0.5; GO_MCP_HELPER=1 exec \"$0\" -test.run=TestMCPHelperProcess", os.Args[0]}, true)
	}
	t0 := time.Now()
	g.mcpRefresh()
	took := time.Since(t0)
	g.mcp.mu.Lock()
	got := 0
	for _, s := range g.mcp.Servers {
		if len(s.Tools) > 0 {
			got++
		}
	}
	g.mcp.mu.Unlock()
	if got != n {
		t.Fatalf("only %d of %d servers answered", got, n)
	}
	// one after another this is 1.5s of sleeping alone
	if took > 1200*time.Millisecond {
		t.Fatalf("%d servers that sleep 0.5s each took %v: they are still probed one after another", n, took)
	}
	t.Logf("%d slow servers scanned in %v", n, took)
}

func TestMCPServerNotAskedAgainWhenUnchanged(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ENV-SKIP: the helper is started through sh here")
	}
	g := testGW(t)
	slowMCPConfig(t, g, 2, "0.4")
	g.mcpRefresh()
	t0 := time.Now()
	g.mcpRefresh() // same commands, nothing changed
	again := time.Since(t0)
	if again > 300*time.Millisecond {
		t.Fatalf("a rescan of unchanged servers took %v: the answers are not cached", again)
	}
	t.Logf("rescan of unchanged servers: %v", again)
}

// The cache path only: the probe itself is exercised elsewhere, and this test
// must never wait on it.
func TestEnvEndpointAnswersFromCache(t *testing.T) {
	g := testGW(t)
	g.mu.Lock()
	g.envCache = []EnvItem{{Name: "seed", Found: true, Version: "1"}}
	g.envAt = time.Now()
	g.mu.Unlock()
	t0 := time.Now()
	w := call(g, "/api/env", map[string]string{})
	fresh := time.Since(t0)
	if w.Code != 200 || fresh > 100*time.Millisecond {
		t.Fatalf("a warm cache took %v (%d)", fresh, w.Code)
	}
	var items []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &items); err != nil || len(items) != 1 {
		t.Fatalf("env body: %v %s", err, w.Body)
	}
	g.mu.Lock()
	g.envAt = time.Now().Add(-time.Hour)
	g.mu.Unlock()
	t0 = time.Now()
	w = call(g, "/api/env", map[string]string{})
	stale := time.Since(t0)
	if w.Code != 200 || stale > 100*time.Millisecond {
		t.Fatalf("a stale cache still made /api/env take %v (%d)", stale, w.Code)
	}
	if !json.Valid(w.Body.Bytes()) {
		t.Fatalf("stale answer is not JSON: %s", w.Body)
	}
	t.Logf("env warm %v, stale %v", fresh, stale)
}
