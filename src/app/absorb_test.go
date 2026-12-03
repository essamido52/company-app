package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// OpenCode import must absorb keys, providers and models into the app's own store,
// skip already-imported keys, and gate image models out of the code pool.
func TestImportOpenCode(t *testing.T) {
	// a fake OpenAI-compatible endpoint standing in for the imported custom provider
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "custom-model-1"}, {"id": "dall-e-3"}}})
	}))
	defer srv.Close()

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	// the importer checks UserConfigDir()/opencode first, which is %AppData% on
	// Windows: the fixture has to be where the importer looks on this OS, not only
	// in the unix-style folder. Both are written, so the test means the same thing
	// on every machine and never depends on a real OpenCode install.
	cfgRoot, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	cfgDir := filepath.Join(cfgRoot, "opencode")
	legacyDir := filepath.Join(home, ".config", "opencode")
	for _, d := range []string{cfgDir, legacyDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cfg := `{
  // OpenCode allows comments
  "provider": {
    "groq": {"options": {"apiKey": "gsk_test_groq_key_123"}},
    "mybox": {"name": "My Box", "options": {"apiKey": "box-key-9", "baseURL": "` + srv.URL + `/v1"}, "models": {"mybox-large": {}, "dall-e-3": {}}},
    "nokey": {"options": {}}
  }
}`
	if err := os.WriteFile(filepath.Join(legacyDir, "opencode.jsonc"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "opencode.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}

	g := testGW(t)
	g.Providers = defaultProviders()
	g.DesignModels = map[string][]string{}
	res := g.importOpenCode()
	if res.Keys != 2 {
		t.Fatalf("want 2 imported keys, got %d (%v)", res.Keys, res.Notes)
	}
	var groqAcc, boxAcc *Account
	g.mu.Lock()
	for i := range g.Accounts {
		switch g.Accounts[i].Provider {
		case "groq":
			groqAcc = &g.Accounts[i]
		case "custom":
			boxAcc = &g.Accounts[i]
		}
	}
	models := append([]string(nil), g.Models["custom"]...)
	design := g.DesignModels["custom"]
	g.mu.Unlock()
	if groqAcc == nil || groqAcc.Key != "gsk_test_groq_key_123" {
		t.Fatalf("groq key not imported: %+v", groqAcc)
	}
	if boxAcc == nil || boxAcc.Extra["base_url"] != srv.URL+"/v1" {
		t.Fatalf("custom provider not imported with its baseURL: %+v", boxAcc)
	}
	found := false
	for _, m := range models {
		if m == "mybox-large" || m == "custom-model-1" {
			found = true
		}
		if m == "dall-e-3" {
			t.Fatal("image model must never reach the code pool")
		}
	}
	if !found {
		t.Fatalf("imported models missing: %v", models)
	}
	if len(design) == 0 {
		t.Fatal("image model must be gated into the media list")
	}

	// second run: no duplicates
	res2 := g.importOpenCode()
	if res2.Keys != 0 {
		t.Fatalf("re-import must add nothing, got %d", res2.Keys)
	}
	g.mu.Lock()
	n := len(g.Accounts)
	g.mu.Unlock()
	if n != 2 {
		t.Fatalf("accounts duplicated: %d", n)
	}
}

func TestStripJSONC(t *testing.T) {
	in := []byte("{\n// comment\n\"a\": \"http://x//y\", /* block */ \"b\": 1\n}")
	var v map[string]any
	if err := json.Unmarshal(stripJSONC(in), &v); err != nil {
		t.Fatal(err)
	}
	if v["a"] != "http://x//y" || v["b"] != float64(1) {
		t.Fatalf("bad strip: %v", v)
	}
}
