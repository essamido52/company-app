package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// With no provider able to serve embeddings, the answer is honest, not fake vectors.
func TestEmbeddingsWithoutProviderIsHonest(t *testing.T) {
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerEmbeddings(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, localReq("POST", "http://127.0.0.1/v1/embeddings", strings.NewReader(`{"input":"hello"}`)))
	if rec.Code != 503 || !strings.Contains(rec.Body.String(), "Cloudflare") {
		t.Fatalf("expected honest 503 naming a real free option: %d %s", rec.Code, rec.Body.String())
	}
}

// A configured OpenAI-compatible provider is used, and the vectors come from it.
func TestEmbeddingsForwardsToConfiguredProvider(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embeddings" || r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(401)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"embedding": []float64{0.1, 0.2, 0.3}}}})
	}))
	defer up.Close()
	g := testGW(t)
	g.Providers = []Provider{{ID: "custom", Name: "C", BaseURL: "{base_url}", Enabled: true, FreeFilter: "all", ExtraFields: []string{"base_url"}}}
	g.Accounts = []Account{{ID: "a1", Provider: "custom", Label: "x", Key: "k", Enabled: true, Extra: map[string]string{"base_url": up.URL}}}
	mux := http.NewServeMux()
	g.registerEmbeddings(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, localReq("POST", "http://127.0.0.1/v1/embeddings", strings.NewReader(`{"input":"hello"}`)))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "0.1") {
		t.Fatalf("embeddings not forwarded: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Gateway-Provider") != "custom" {
		t.Fatalf("provider header: %q", rec.Header().Get("X-Gateway-Provider"))
	}
	// input is required
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, localReq("POST", "http://127.0.0.1/v1/embeddings", strings.NewReader(`{}`)))
	if rec.Code != 400 {
		t.Fatalf("missing input accepted: %d", rec.Code)
	}
}
