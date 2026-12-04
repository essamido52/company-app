package app

// A38: the program says what it recorded about this machine, and when it recorded it.
// Installed comes from the stored inventory (a file or PATH lookup), running only from a
// real connection test, and a model list read is shown with the time of the read.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func suggStatus(g *Gateway, name string) string {
	for _, s := range g.suggestions() {
		if s.Name == name {
			return s.Status
		}
	}
	return "<missing row>"
}

// installed-ness for a local tool comes from the stored inventory with its scan time:
// no live read on every render, and a tool that is gone is never shown as installed.
func TestLocalToolStatusComesFromInventory(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	g := testGW(t)

	// llama.cpp is detected by its folder, so the test controls it without touching PATH
	dir := filepath.Join(home, "llama.cpp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "llamacpp"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if st := suggStatus(g, "llama.cpp"); !strings.Contains(st, "ماحصلش فحص") {
		t.Fatalf("before any scan the row must say there was no scan, got %q", st)
	}
	g.inventoryRefresh("test")
	st := suggStatus(g, "llama.cpp")
	if !strings.Contains(st, "متثبت") || !strings.Contains(st, "آخر فحص") {
		t.Fatalf("an installed tool must show with its scan time, got %q", st)
	}
	if strings.Contains(st, "شغال") {
		t.Fatalf("installed is not running: %q", st)
	}
	// gone from the disk, but the inventory has not been rescanned: the record stands
	os.RemoveAll(dir)
	if st := suggStatus(g, "llama.cpp"); !strings.Contains(st, "متثبت") {
		t.Fatalf("the recorded inventory changed without a scan: %q", st)
	}
	g.inventoryRefresh("test")
	if st := suggStatus(g, "llama.cpp"); !strings.Contains(st, "اتشال") {
		t.Fatalf("a removed tool must be shown as removed after a scan, got %q", st)
	}
}

// the stored inventory is what /api/inventory reports, and the refresh endpoint reconciles
func TestInventoryEndpointReportsStoredAndRefreshes(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	g := testGW(t)
	g.inventoryRefresh("first run")
	srv := httptest.NewServer(g.Handler())
	defer srv.Close()

	get := func() map[string]any {
		resp, err := srv.Client().Get(srv.URL + "/api/inventory")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var m map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := get()
	if at, _ := m["last_scan"].(string); at == "" {
		t.Fatalf("the inventory must report its last scan time: %v", m)
	}
	before, _ := m["last_scan"].(string)

	cfgDir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(cfgDir, "opencode.json")
	if err := os.WriteFile(cfg, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Client().Post(srv.URL+"/api/inventory/refresh", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	if ok, _ := out["ok"].(bool); !ok {
		t.Fatalf("refresh failed: %v", out)
	}
	if at, _ := out["last_scan"].(string); at == "" {
		t.Fatalf("a refresh must record its scan time (before %q, got %v)", before, out["last_scan"])
	}
	diff, _ := out["diff"].(map[string]any)
	added, _ := diff["added"].([]any)
	if len(added) == 0 {
		t.Fatalf("a config created since the last scan must be recorded as added: %v", out["diff"])
	}
	// and the new config is in the stored inventory now
	m = get()
	found := false
	items, _ := m["items"].([]any)
	for _, raw := range items {
		it, _ := raw.(map[string]any)
		if it["kind"] == "opencode-config" && it["state"] == "present" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the new config is not in the inventory after a refresh: %v", m["items"])
	}
}

// a provider's model list read is recorded with its time and result, and the status
// endpoint reports that, not a live claim.
func TestProviderModelReadTimeIsRecordedAndServed(t *testing.T) {
	g := testGW(t)
	g.mu.Lock()
	g.Providers = []Provider{
		{ID: "stat", Name: "Static", Enabled: true, StaticModels: []string{"m-1"}},
		{ID: "dead", Name: "Dead", Enabled: true, BaseURL: "http://127.0.0.1:1/v1"},
	}
	g.Accounts = []Account{
		{ID: "a1", Provider: "stat", Key: "k", Enabled: true},
		{ID: "a2", Provider: "dead", Key: "k", Enabled: true},
	}
	g.mu.Unlock()
	g.RefreshModels()
	at := g.modelsAt["stat"]
	if at == "" || !strings.Contains(at, "قائمة ثابتة") {
		t.Fatalf("the read time of a static list must be recorded, got %q", at)
	}
	if dead := g.modelsAt["dead"]; !strings.Contains(dead, "فشل") {
		t.Fatalf("a failed read must be recorded with its failure, got %q", dead)
	}
	var stored map[string]string
	if err := readJSON(g.P.ModelsScan(), &stored); err != nil || stored["stat"] == "" {
		t.Fatalf("the read times must survive a restart: %v %v", err, stored)
	}
	// the status endpoint shows the recorded time per provider
	srv := httptest.NewServer(g.Handler())
	defer srv.Close()
	resp, err := srv.Client().Get(srv.URL + "/api/status")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var st map[string]any
	json.NewDecoder(resp.Body).Decode(&st)
	provs, _ := st["providers"].([]any)
	seen := false
	for _, raw := range provs {
		p, _ := raw.(map[string]any)
		if p["id"] == "stat" {
			seen = true
			if s, _ := p["models_at"].(string); !strings.Contains(s, "قائمة ثابتة") {
				t.Fatalf("status must carry the recorded read time, got %v", p["models_at"])
			}
		}
	}
	if !seen {
		t.Fatalf("the provider is missing from /api/status")
	}
}

// a local service is reported with the time of the connection test that produced it
func TestLocalServiceProbeCarriesCheckTime(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	defer up.Close()
	port, err := strconv.Atoi(strings.Split(up.URL, ":")[2])
	if err != nil {
		t.Fatal(err)
	}
	res := probeLocalServices([]localServiceProbe{
		{"fake-up", port, "/v1/models"},
		{"fake-down", 1, "/health"},
	})
	for _, s := range res {
		if s.Checked == "" {
			t.Fatalf("%s: no check time on the probe result: %+v", s.Name, s)
		}
	}
	if !res[0].Up {
		t.Fatal("a service that answered must be up")
	}
	if res[1].Up {
		t.Fatal("a dead port must not be up")
	}
}

// a scanned MCP config that is removed is not read again, and its server leaves the list
func TestMCPRemovedConfigIsNotReadAgain(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	g := testGW(t)
	dir := filepath.Join(home, "scan")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(dir, "one.json")
	doc := map[string]any{"mcpServers": map[string]any{"srv": map[string]any{"command": "true"}}}
	b, _ := json.Marshal(doc)
	if err := os.WriteFile(cfg, b, 0o644); err != nil {
		t.Fatal(err)
	}
	g.mcpRefresh()
	if !mcpHas(g, "srv") {
		t.Fatal("a config on the disk must be found and listed as waiting for consent")
	}
	if err := os.Remove(cfg); err != nil {
		t.Fatal(err)
	}
	g.mcpRefresh()
	if mcpHas(g, "srv") {
		t.Fatal("a config that is gone must not be read again")
	}
}

func mcpHas(g *Gateway, name string) bool {
	g.mcp.mu.Lock()
	defer g.mcp.mu.Unlock()
	for _, s := range g.mcp.Servers {
		if s.Name == name {
			return true
		}
	}
	return false
}

// the linux row has an explicit refresh that looks again instead of answering from cache
func TestLinuxRefreshEndpointSkipsTheCache(t *testing.T) {
	wslCache.mu.Lock()
	wslCache.at = time.Now().Add(-time.Minute)
	wslCache.st = wslStatus{State: "unknown", Note: "cached answer"}
	wslCache.mu.Unlock()
	t.Cleanup(func() {
		wslCache.mu.Lock()
		wslCache.at = time.Time{}
		wslCache.mu.Unlock()
	})
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerDesktop(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/linux/refresh", nil))
	if rec.Code != 200 {
		t.Fatalf("refresh returned %d: %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	if st, _ := out["state"].(string); st == "" || st == "unknown" {
		t.Fatalf("the refresh must look again, not return the cached answer: %v", out)
	}
	wslCache.mu.Lock()
	at := wslCache.at
	wslCache.mu.Unlock()
	if time.Since(at) > 30*time.Second {
		t.Fatal("the refresh must take a fresh look and store it")
	}
	// and it is a POST only: a GET must not force a detection
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, httptest.NewRequest("GET", "/api/linux/refresh", nil))
	if rec2.Code != 405 {
		t.Fatalf("GET on the refresh endpoint must be refused, got %d", rec2.Code)
	}
}
