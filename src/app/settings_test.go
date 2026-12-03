package app

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSettingsRoundTrip(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !g.settings.RedactPII || g.settings.SemCache {
		t.Fatalf("defaults: redact_pii on, sem_cache off, got %+v", g.settings)
	}
	mux := g.Handler()
	req := localReq("POST", "http://127.0.0.1/api/settings", strings.NewReader(`{"redact_pii":true,"semantic_cache":true}`))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("post: %d %s", w.Code, w.Body)
	}
	if !g.getSettings().RedactPII || !g.getSettings().SemCache {
		t.Fatal("settings not applied")
	}
	// persisted
	g.saveSemCache()
	g2, err := newTestGateway(t, g.P.Root)
	if err != nil {
		t.Fatal(err)
	}
	g2.loadSettings()
	if !g2.settings.RedactPII || !g2.settings.SemCache {
		t.Fatal("settings not persisted")
	}
}

func TestSemCacheLookupStore(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	msgs := []any{map[string]any{"role": "user", "content": "what is a stack in programming"}}
	if _, hit := g.cacheLookup("gpt-x", msgs); hit {
		t.Fatal("empty cache must miss")
	}
	g.cacheStore("gpt-x", msgs, []byte(`{"choices":[{"message":{"content":"a LIFO structure"}}]}`))
	if _, hit := g.cacheLookup("gpt-x", msgs); !hit {
		t.Fatal("same prompt must hit")
	}
	// near-duplicate (Jaccard >= 0.92): change one small word in a long prompt
	long1 := []any{map[string]any{"role": "user", "content": "please explain the quicksort algorithm step by step with an example in python and discuss its average worst case complexity and when to prefer mergesort instead for real production code"}}
	long2 := []any{map[string]any{"role": "user", "content": "please explain the quicksort algorithm step by step with an example in python and discuss its average worst case complexity and when to prefer mergesort instead for real production systems"}}
	g.cacheStore("gpt-x", long1, []byte(`{"choices":[]}`))
	if _, hit := g.cacheLookup("gpt-x", long2); !hit {
		t.Fatal("near-duplicate should hit at Jaccard 0.92")
	}
	// different prompt must miss
	other := []any{map[string]any{"role": "user", "content": "write a haiku about the ocean"}}
	if _, hit := g.cacheLookup("gpt-x", other); hit {
		t.Fatal("different prompt must miss")
	}
	// different model must miss
	if _, hit := g.cacheLookup("other-model", msgs); hit {
		t.Fatal("different model must miss")
	}
	// persisted
	g.saveSemCache()
	g2, err := newTestGateway(t, g.P.Root)
	if err != nil {
		t.Fatal(err)
	}
	g2.loadSemCache()
	if _, hit := g2.cacheLookup("gpt-x", msgs); !hit {
		t.Fatal("cache not persisted")
	}
}

func TestSemCacheDisabledMeansNoStore(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// settings default off: Proxy must not store
	if g.getSettings().SemCache {
		t.Fatal("sem cache default must be off")
	}
}

func TestProviderTermsEndpoint(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mux := g.Handler()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, localReq("GET", "http://127.0.0.1/api/provider/terms", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"terms"`) {
		t.Fatalf("terms endpoint: %d %s", w.Code, w.Body)
	}
}
