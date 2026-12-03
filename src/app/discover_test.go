package app

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSuggestionsEndpoint(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mux := g.Handler()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, localReq("GET", "http://127.0.0.1/api/suggest", nil))
	body := w.Body.String()
	if w.Code != 200 {
		t.Fatalf("suggest: %d", w.Code)
	}
	// must mention known API providers and local tools by name
	for _, want := range []string{"Groq", "Ollama", "kind"} {
		if !strings.Contains(body, want) {
			t.Fatalf("suggest missing %q: %s", want, body)
		}
	}
}

func TestSuggestionsMarkInstalled(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// cloudflare is a default provider with no account -> not installed
	// openrouter default has no account either; add one
	g.Accounts = append(g.Accounts, Account{ID: "a1", Provider: "openrouter", Label: "test", Key: "sk-test", Enabled: true})
	sug := g.suggestions()
	var or *suggestion
	for i := range sug {
		if sug[i].Name == "OpenRouter" {
			or = &sug[i]
		}
	}
	if or == nil || or.Status != "متظبط" {
		t.Fatalf("openrouter with account must be marked متظبط: %+v", or)
	}
}
