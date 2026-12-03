package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCatalogSuggestionsAndRefresh(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// no file: no extra suggestions
	if got := g.catalogSuggestions(map[string]bool{}); len(got) != 0 {
		t.Fatal("no catalog file must mean no extra suggestions")
	}
	// refresh from a server
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"entries": []map[string]string{
			{"name": "vLLM", "kind": "تنزيل على الجهاز", "how": "سيرفر محلي"},
			{"name": "OpenRouter", "kind": "API مباشرة", "how": "dup skipped"},
		}})
	}))
	defer srv.Close()
	g.refreshCatalog(UpdateConfig{WebBase: srv.URL, Repo: "o/r"})
	got := g.catalogSuggestions(map[string]bool{"OpenRouter": true})
	if len(got) != 1 || got[0].Name != "vLLM" {
		t.Fatalf("catalog merge wrong: %+v", got)
	}
	// ideas render with the idea status
	_ = got
	sug := g.suggestions()
	foundVLLM := false
	for _, s2 := range sug {
		if s2.Name == "vLLM" {
			foundVLLM = true
		}
	}
	if !foundVLLM {
		t.Fatal("catalog entries must appear in /api/suggest items")
	}
}
