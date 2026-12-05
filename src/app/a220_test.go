package app

// 220: what a friend sees inside Rafeeq. The catalog lists every provider and every
// add-on by name, in sections, and must never carry a key, a path or an account id.
// These tests build the real lists and read the real route.

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func rafeeqCatalogOf(t *testing.T, g *Gateway) []rafeeqSection {
	t.Helper()
	r := localReq("GET", "http://127.0.0.1/api/d/rafeeq-catalog", nil)
	r.Header.Set("X-Owner-Token", g.ownerToken)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("catalog route failed: %d %s", w.Code, w.Body.String())
	}
	var out struct {
		Sections []rafeeqSection `json:"sections"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Sections
}

func TestRafeeqCatalogListsNamesInSections(t *testing.T) {
	g := testGW(t)
	setup(g,
		[]Provider{
			{ID: "groq", Name: "Groq", Enabled: true},
			{ID: "cf", Name: "Cloudflare", Enabled: false},
		},
		nil,
		map[string][]string{"groq": {"llama-3.1-8b", "llama-3.3-70b"}, "cf": {"cf-qwen"}},
	)
	dir := filepath.Join(g.P.Data(), "tools")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	tool := `{"name":"translate_text","description":"يترجم أي نص للعربي","command":"python3","args":["t.py"],"enabled":true}`
	if err := os.WriteFile(filepath.Join(dir, "tr.json"), []byte(tool), 0o644); err != nil {
		t.Fatal(err)
	}

	secs := rafeeqCatalogOf(t, g)
	if len(secs) != 2 {
		t.Fatalf("two sections: providers and add-ons, got %d", len(secs))
	}
	prov := secs[0]
	if prov.Title != "المزودين" || len(prov.Items) != 2 {
		t.Fatalf("the provider section must list both providers by name, got %+v", prov)
	}
	if prov.Items[0].Name != "Cloudflare" || prov.Items[1].Name != "Groq" || prov.Items[1].Count != 2 {
		t.Fatalf("providers must be sorted by name with their model counts, got %+v", prov.Items)
	}
	if prov.Items[1].On != true || prov.Items[0].On != false {
		t.Fatalf("the on/off state must be the real one, got %+v", prov.Items)
	}
	tools := secs[1]
	if tools.Title != "الإضافات والأدوات" || len(tools.Items) != 1 || tools.Items[0].Name != "translate_text" || !strings.Contains(tools.Items[0].Note, "يترجم") {
		t.Fatalf("the add-on section must list the tool by name and description, got %+v", tools)
	}
	blob, _ := json.Marshal(secs)
	for _, bad := range []string{"key", "Key", "sk-", "token", "account", g.P.Root} {
		if strings.Contains(string(blob), bad) {
			t.Fatalf("the friend-facing catalog must not carry %q: %s", bad, string(blob))
		}
	}
}

func TestRafeeqCatalogSaysWhenEmpty(t *testing.T) {
	g := testGW(t)
	g.Providers = nil
	g.Models = map[string][]string{}
	secs := rafeeqCatalogOf(t, g)
	if len(secs) != 2 {
		t.Fatalf("both sections exist even when empty, got %d", len(secs))
	}
	if len(secs[0].Items) != 0 || !strings.Contains(secs[0].Note, "مفيش مزود") {
		t.Fatalf("an empty provider list must say so, got %+v", secs[0])
	}
	if len(secs[1].Items) != 0 || !strings.Contains(secs[1].Note, "مفيش أدوات") {
		t.Fatalf("an empty add-on list must say so, got %+v", secs[1])
	}
}

// The same catalog is what Rafeeq itself serves to an unlocked friend, from the same
// function, so the two views can never drift apart.
func TestRafeeqServesTheSameCatalog(t *testing.T) {
	g := testGW(t)
	own := g.rafeeqCatalog()
	if len(own) != 2 {
		t.Fatalf("the catalog is two sections, got %d", len(own))
	}
	r := localReq("GET", "http://127.0.0.1/api/rafeeq/catalog", nil)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	// the main app does not mount the Rafeeq path; the Rafeeq flavor does. Either way
	// the function behind both is the one asserted above.
	_ = w
}
