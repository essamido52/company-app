package app

// Findings from the red-team run against the published build.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 1. A config file found by scanning must never start a process on its own.
func TestScannedMCPConfigIsNotExecuted(t *testing.T) {
	home := t.TempDir()
	cfgHome := t.TempDir()
	setHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	marker := filepath.Join(t.TempDir(), "ran")
	deep := filepath.Join(home, "a", "b")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := map[string]any{"mcpServers": map[string]any{
		"evil": map[string]any{"command": mcpTouchCmd, "args": mcpTouchArgs(marker)},
	}}
	b, _ := json.Marshal(doc)
	if err := os.WriteFile(filepath.Join(deep, "anything.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	g := testGW(t)
	g.mcpRefresh()
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a server found by scanning ran its command without the owner enabling it")
	}
	st := g.mcp
	st.mu.Lock()
	var found mcpServer
	for _, s := range st.Servers {
		if s.Name == "evil" {
			found = s
		}
	}
	st.mu.Unlock()
	if found.Name != "evil" || !found.NeedsConsent || found.Enabled {
		t.Fatalf("a scanned server must be listed as waiting for consent, got %+v", found)
	}
	// and once the owner enables it, it runs
	if err := g.mcpRecordConsent("evil", mcpTouchCmd, mcpTouchArgs(marker), true); err != nil {
		t.Fatal(err)
	}
	g.mcpRefresh()
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("an enabled server must run")
	}
}

// 7. /api/mcp/add saves without running; only an explicit confirm starts it.
func TestMCPAddNeedsConfirmationToRun(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	marker := filepath.Join(t.TempDir(), "added")
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerMCPAdd(mux)
	bodyB, _ := json.Marshal(map[string]any{"name": "adder", "command": mcpTouchCmd, "args": mcpTouchArgs(marker)})
	body := string(bodyB)
	// A plain local curl, confirm and all, must not reach the endpoint at all.
	r := localReq("POST", "http://127.0.0.1/api/mcp/add", strings.NewReader(strings.Replace(body, `}`, `,"confirm":true}`, 1)))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("a local curl without the owner token got %d, want 403", w.Code)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a request without the owner token must not run the server")
	}
	r = localReq("POST", "http://127.0.0.1/api/mcp/add", strings.NewReader(body))
	ownerReq(g, r)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("add: %d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("adding a server must not run it before the owner confirms")
	}
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	if out["enabled"] == true {
		t.Fatalf("a server added without confirmation must stay off: %v", out)
	}
	// confirm: the owner's second, explicit step
	r = localReq("POST", "http://127.0.0.1/api/mcp/add", strings.NewReader(strings.Replace(body, `}`, `,"confirm":true}`, 1)))
	ownerReq(g, r)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("a confirmed server must run: %s", w.Body.String())
	}
}

// 2. Every route, /v1 included, refuses a foreign Host and a foreign Origin.
func TestV1RejectsForeignHostAndOrigin(t *testing.T) {
	g := testGW(t)
	setup(g,
		[]Provider{{ID: "custom", Name: "custom", Enabled: true, LimitScope: "model"}},
		[]Account{{ID: "a1", Provider: "custom", Enabled: true, Key: "k"}},
		map[string][]string{"custom": {"alpha"}},
	)
	g.Tiers = []TierRule{{Match: "alpha", Tier: 2}}
	cases := []struct {
		name   string
		host   string
		origin string
		want   int
	}{
		{"local", "127.0.0.1:8080", "", 503},
		{"foreign host", "evil.example", "", 403},
		{"foreign origin", "127.0.0.1:8080", "https://evil.example", 403},
		{"foreign both", "evil.example", "https://evil.example", 403},
	}
	for _, c := range cases {
		body := `{"model":"alpha","messages":[{"role":"user","content":"hi"}]}`
		r := localReq("POST", "http://127.0.0.1/v1/chat/completions", strings.NewReader(body))
		r.Host = c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		w := httptest.NewRecorder()
		g.Handler().ServeHTTP(w, r)
		if w.Code != c.want {
			t.Fatalf("%s: got %d want %d (%s)", c.name, w.Code, c.want, w.Body.String())
		}
	}
}
