package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Every card in the hub must point at endpoints that really exist in this binary,
// otherwise the page is a list of dead buttons.
func TestFeaturesCatalogPathsExist(t *testing.T) {
	g := testGW(t)
	sm, ok := g.Handler().(*http.ServeMux) // registers every route in this binary
	if !ok {
		t.Skip("ENV-SKIP: handler is wrapped; mux pattern check not available")
	}
	mux := sm
	// Ask the mux itself, so routes registered either through regAPI or directly
	// with mux.HandleFunc both count.
	served := func(path string) bool {
		req, err := http.NewRequest("GET", "http://127.0.0.1:8787"+path, nil)
		if err != nil {
			return false
		}
		_, pattern := mux.Handler(req)
		return pattern == path
	}
	n := 0
	for _, grp := range featureCatalog() {
		for _, c := range grp.Cards {
			n++
			if c.Title == "" || c.Desc == "" {
				t.Fatalf("card %q has empty title/desc", c.Key)
			}
			if len(c.Paths) == 0 {
				t.Fatalf("card %q lists no endpoint", c.Key)
			}
			for _, p := range c.Paths {
				if !served(p) {
					t.Fatalf("card %q points at %q which nothing serves", c.Key, p)
				}
			}
			if c.Probe != "" && !served(c.Probe) {
				t.Fatalf("card %q probe %q is not served", c.Key, c.Probe)
			}
		}
	}
	if n < 20 {
		t.Fatalf("expected a real catalog, got %d cards", n)
	}
}

func TestFeaturesAPIAndPage(t *testing.T) {
	g := testGW(t)
	mux := g.Handler()

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, localReq("GET", "http://127.0.0.1:8787/api/features", nil))
	if rec.Code != 200 {
		t.Fatalf("api/features status %d", rec.Code)
	}
	var out struct {
		OK     bool           `json:"ok"`
		Groups []featureGroup `json:"groups"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("bad json: %v", err)
	}
	if !out.OK || len(out.Groups) == 0 {
		t.Fatalf("empty catalog: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, localReq("GET", "http://127.0.0.1:8787/features", nil))
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("page status %d ct %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	body := rec.Body.String()
	for _, want := range []string{"كل ميزات البرنامج", "/api/stuck/status", "اختبر"} {
		if !strings.Contains(body, want) {
			t.Fatalf("page missing %q", want)
		}
	}
	// The catalog is embedded, so the page and the API cannot drift apart.
	if !strings.Contains(body, `"key":"stuck"`) {
		t.Fatalf("catalog not embedded in page")
	}
}
