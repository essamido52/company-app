package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Anthropic /v1/messages round trip through the gateway pipeline.
func TestAnthropicAdapterRoundTrip(t *testing.T) {
	srv := anthropicUpstream(t)
	defer srv.Close()
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	setup(g, []Provider{{ID: "p1", Name: "p1", BaseURL: srv.URL + "/v1", Enabled: true, LimitScope: "account", CooldownSec: 60}},
		[]Account{{ID: "a1", Provider: "p1", Label: "k", Key: "K", Enabled: true}},
		map[string][]string{"p1": {"m1"}})
	body := `{"model":"m1","max_tokens":100,"system":"be terse","messages":[{"role":"user","content":"hi"}]}`
	r := localReq("POST", "http://127.0.0.1/v1/messages", strings.NewReader(body))
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	var out struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		Role string `json:"role"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("not anthropic shape: %v: %s", err, w.Body.String())
	}
	if out.Role != "assistant" || len(out.Content) == 0 || out.Content[0].Text == "" {
		t.Fatalf("bad anthropic response: %s", w.Body.String())
	}
}

// Ollama /api/chat round trip.
func TestOllamaAdapterRoundTrip(t *testing.T) {
	srv := anthropicUpstream(t)
	defer srv.Close()
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	setup(g, []Provider{{ID: "p1", Name: "p1", BaseURL: srv.URL + "/v1", Enabled: true, LimitScope: "account", CooldownSec: 60}},
		[]Account{{ID: "a1", Provider: "p1", Label: "k", Key: "K", Enabled: true}},
		map[string][]string{"p1": {"m1"}})
	body := `{"model":"m1","messages":[{"role":"user","content":"hi"}],"stream":false}`
	r := localReq("POST", "http://127.0.0.1/api/chat", strings.NewReader(body))
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	var out struct {
		Message struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"message"`
		Done bool `json:"done"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Message.Content == "" || !out.Done {
		t.Fatalf("bad ollama response: %v: %s", err, w.Body.String())
	}
}

// PII redaction is applied before the request reaches the provider when enabled.
func TestProxyRedactsPII(t *testing.T) {
	var seen string
	srv := httptest.NewServer(jsonUpstream(func(m map[string]any) {
		msgs, _ := m["messages"].([]any)
		if len(msgs) > 0 {
			mm, _ := msgs[0].(map[string]any)
			seen, _ = mm["content"].(string)
		}
	}))
	defer srv.Close()
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	setup(g, []Provider{{ID: "p1", Name: "p1", BaseURL: srv.URL + "/v1", Enabled: true, LimitScope: "account", CooldownSec: 60}},
		[]Account{{ID: "a1", Provider: "p1", Label: "k", Key: "K", Enabled: true}},
		map[string][]string{"p1": {"m1"}})
	g.settings.RedactPII = true
	body := `{"model":"m1","messages":[{"role":"user","content":"my mail is a@b.com"}]}`
	r := localReq("POST", "http://127.0.0.1/v1/chat/completions", strings.NewReader(body))
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if seen != "my mail is [بريد محذوف]" {
		t.Fatalf("upstream saw %q", seen)
	}
	if w.Header().Get("X-PII-Redacted") != "1" {
		t.Fatal("missing X-PII-Redacted header")
	}
}

func anthropicUpstream(t *testing.T) *httptest.Server {
	return httptest.NewServer(jsonUpstream(nil))
}

func jsonUpstream(capture func(map[string]any)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		json.NewDecoder(r.Body).Decode(&m)
		if capture != nil {
			capture(m)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": "hello back"}, "finish_reason": "stop"}},
		})
	})
}

// New handoff8 adapters round trip through the gateway.
func TestNewAdaptersRoundTrip(t *testing.T) {
	srv := httptest.NewServer(jsonUpstream(nil))
	defer srv.Close()
	mk := func() *Gateway {
		g, err := newTestGateway(t, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		setup(g, []Provider{{ID: "p1", Name: "p1", BaseURL: srv.URL + "/v1", Enabled: true, LimitScope: "account", CooldownSec: 60}},
			[]Account{{ID: "a1", Provider: "p1", Label: "k", Key: "K", Enabled: true}},
			map[string][]string{"p1": {"dep1", "tgi", "llama-3.3-70b", "gemini-2"}})
		g.Tiers = []TierRule{{Match: "llama", Tier: 2}} // auto routing needs a named tier, like the real defaults
		return g
	}
	post := func(g *Gateway, path, body string) *httptest.ResponseRecorder {
		r := localReq("POST", "http://127.0.0.1"+path, strings.NewReader(body))
		w := httptest.NewRecorder()
		g.Handler().ServeHTTP(w, r)
		return w
	}
	// Azure OpenAI: passthrough shape, deployment from path
	w := post(mk(), "/openai/deployments/dep1/chat/completions", `{"messages":[{"role":"user","content":"hi"}]}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "hello back") {
		t.Fatalf("azure: %d %s", w.Code, w.Body.String())
	}
	// Cohere v1
	w = post(mk(), "/v1/chat", `{"model":"dep1","message":"hi"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "hello back") {
		t.Fatalf("cohere: %d %s", w.Code, w.Body.String())
	}
	// HF TGI
	w = post(mk(), "/generate", `{"inputs":"hi"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "generated_text") {
		t.Fatalf("tgi: %d %s", w.Code, w.Body.String())
	}
	// llama.cpp
	w = post(mk(), "/completion", `{"prompt":"hi"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "hello back") {
		t.Fatalf("llamacpp: %d %s", w.Code, w.Body.String())
	}
	// Vertex
	w = post(mk(), "/v1/projects/p/locations/l/publishers/google/models/gemini-2:generateContent", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "candidates") {
		t.Fatalf("vertex: %d %s", w.Code, w.Body.String())
	}
}

// Quota-aware preemptive switch: remaining<=1 cools the account+model.
func TestNoteRateLimitPreemptive(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := Provider{ID: "p1", CooldownSec: 60}
	a := Account{ID: "a1", Provider: "p1"}
	h := http.Header{}
	h.Set("X-RateLimit-Remaining-Requests", "1")
	h.Set("X-RateLimit-Reset-Requests", "30s")
	g.noteRateLimit(a, p, "m1", h)
	if !g.cool[coolKey(p, a, "m1")].After(g.now()) {
		t.Fatal("account+model must cool when remaining is 1")
	}
	h2 := http.Header{}
	h2.Set("X-RateLimit-Remaining-Requests", "50")
	g2, _ := newTestGateway(t, t.TempDir())
	g2.noteRateLimit(a, p, "m1", h2)
	if g2.cool[coolKey(p, a, "m1")].After(g2.now()) {
		t.Fatal("healthy remaining must not cool")
	}
}

// Regression: vertexAdapter.parse used to panic (slice bounds [7:2]) on any
// path without "/models/" — caught by the protocol_adapters self-check.
func TestVertexParseRejectsPathWithoutModels(t *testing.T) {
	r, _ := http.NewRequest("POST", "/x", nil)
	if _, err := vertexAdapter.parse([]byte(`{"contents":[]}`), r); err == nil {
		t.Fatal("path without /models/ must return an error, not panic or succeed")
	}
	r2, _ := http.NewRequest("POST", "/v1/projects/p/locations/l/models/gemini-2.0-flash:generateContent", nil)
	out, err := vertexAdapter.parse([]byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`), r2)
	if err != nil {
		t.Fatal(err)
	}
	if out["model"] != "gemini-2.0-flash" {
		t.Fatalf("model extraction broke: %v", out["model"])
	}
}

// The self-check must exercise every adapter through a path its match accepts.
func TestProtocolAdaptersSelfCheckPasses(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rep := g.RunSelfCheck()
	for _, it := range rep.Items {
		if it.ID == "protocol_adapters" && it.Status != "pass" {
			t.Fatalf("protocol_adapters = %s: %s", it.Status, it.Detail)
		}
	}
}
