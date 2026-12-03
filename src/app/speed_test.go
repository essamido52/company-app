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
		t.Skip("the helper is started through sh here")
	}
	g := testGW(t)
	const n = 3
	slowMCPConfig(t, g, n, "0.5")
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
		t.Skip("the helper is started through sh here")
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

// items2Env keeps the shape the handler stores.
func items2Env(g *Gateway) []EnvItem {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.envCache
}

func TestEnvEndpointAnswersFromCache(t *testing.T) {
	g := testGW(t)
	t0 := time.Now()
	w := call(g, "/api/env", map[string]string{})
	first := time.Since(t0)
	if w.Code != 200 {
		t.Fatalf("env: %d %s", w.Code, w.Body)
	}
	var items []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &items); err != nil {
		t.Fatalf("env is not a JSON list: %v (%s)", err, w.Body)
	}
	// the first call ever does the probe once so the card is never empty; after
	// that every call is answered from the cache
	if first > 3*time.Second {
		t.Fatalf("the cold /api/env call took %v", first)
	}
	for i := 0; i < 100; i++ {
		g.mu.Lock()
		ready := g.envCache != nil
		g.mu.Unlock()
		if ready {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	// an old cache must not make the page wait: answer from it and refresh behind
	g.mu.Lock()
	g.envCache, g.envAt = items2Env(g), time.Now().Add(-time.Hour)
	g.mu.Unlock()
	t0 = time.Now()
	w = call(g, "/api/env", map[string]string{})
	staleAnswer := time.Since(t0)
	if w.Code != 200 || staleAnswer > 100*time.Millisecond {
		t.Fatalf("a stale cache still made /api/env take %v (%d)", staleAnswer, w.Code)
	}
	t.Logf("env cold %v, stale-cache answer %v", first, staleAnswer)
}
