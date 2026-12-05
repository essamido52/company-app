package app

// 27: one engine step is capped. The cap is sent as max_tokens, it is saved, it is
// clamped to a sane range, and it never rewrites a request that came from outside.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func capUpstream(t *testing.T, got *map[string]any) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/models") {
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "alpha"}}})
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		*got = body
		w.Write([]byte(`{"choices":[{"message":{"content":"تمام"}}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func capGateway(t *testing.T, url string) *Gateway {
	t.Helper()
	g := testGW(t)
	setup(g,
		[]Provider{{ID: "custom", Name: "custom", BaseURL: "{base_url}", Enabled: true, LimitScope: "model", RotateAccounts: true}},
		[]Account{{ID: "a1", Provider: "custom", Label: "k1", Key: "good", Enabled: true, Extra: map[string]string{"base_url": url + "/v1"}}},
		map[string][]string{"custom": {"alpha"}})
	return g
}

func capGet(t *testing.T, g *Gateway, path string) *httptest.ResponseRecorder {
	t.Helper()
	r := localReq("GET", "http://127.0.0.1"+path, nil)
	r.Header.Set("X-Owner-Token", g.ownerToken)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	return w
}

func TestEngineStepHasADefaultTokenCap(t *testing.T) {
	var got map[string]any
	srv := capUpstream(t, &got)
	g := capGateway(t, srv.URL)

	if _, _, err := g.chatLLM(context.Background(), "alpha", "proj", []Msg{{"user", "اكتب حاجة"}}); err != nil {
		t.Fatal(err)
	}
	mt, ok := got["max_tokens"].(float64)
	if !ok || int(mt) != defaultStepMaxTokens {
		t.Fatalf("27: a step must carry max_tokens=%d, the provider got %v", defaultStepMaxTokens, got["max_tokens"])
	}
}

func TestEngineTokenCapIsSavedAndClamped(t *testing.T) {
	var got map[string]any
	srv := capUpstream(t, &got)
	g := capGateway(t, srv.URL)

	if w := call(g, "/api/engine/maxtokens", map[string]any{"max_tokens": 512}); w.Code != 200 {
		t.Fatalf("saving the cap failed: %d %s", w.Code, w.Body.String())
	}
	if _, _, err := g.chatLLM(context.Background(), "alpha", "proj", []Msg{{"user", "x"}}); err != nil {
		t.Fatal(err)
	}
	if mt, _ := got["max_tokens"].(float64); int(mt) != 512 {
		t.Fatalf("27: the saved cap must be used, the provider got %v", got["max_tokens"])
	}

	// a value below the floor is raised to it, not accepted as is
	if w := call(g, "/api/engine/maxtokens", map[string]any{"max_tokens": 10}); w.Code != 200 {
		t.Fatalf("saving a tiny cap failed: %d", w.Code)
	}
	if v := g.stepMaxTokens(); v != minStepMaxTokens {
		t.Fatalf("27: a tiny cap must be raised to %d, got %d", minStepMaxTokens, v)
	}
	// and a huge one is lowered
	call(g, "/api/engine/maxtokens", map[string]any{"max_tokens": 999999})
	if v := g.stepMaxTokens(); v != maxStepMaxTokens {
		t.Fatalf("27: a huge cap must be lowered to %d, got %d", maxStepMaxTokens, v)
	}
	// zero goes back to the default, it does not mean "no cap"
	call(g, "/api/engine/maxtokens", map[string]any{"max_tokens": 0})
	if v := g.stepMaxTokens(); v != defaultStepMaxTokens {
		t.Fatalf("27: zero must mean the default %d, got %d", defaultStepMaxTokens, v)
	}
}

func TestEngineTokenCapNeverRewritesAnOutsideRequest(t *testing.T) {
	var got map[string]any
	srv := capUpstream(t, &got)
	g := capGateway(t, srv.URL)

	b, _ := json.Marshal(map[string]any{"model": "alpha", "messages": []map[string]string{{"role": "user", "content": "من بره"}}})
	req := httptest.NewRequest("POST", "http://127.0.0.1/v1/chat/completions", bytes.NewReader(b))
	rec := httptest.NewRecorder()
	g.Proxy(rec, req)
	if got["model"] == nil {
		t.Fatalf("27: the outside request never reached the provider, the check proves nothing: %v", got)
	}
	if _, has := got["max_tokens"]; has {
		t.Fatalf("27: an outside client's request must pass through untouched, got max_tokens=%v", got["max_tokens"])
	}
}

func TestEngineTokenCapGetShowsTheDefault(t *testing.T) {
	g := testGW(t)
	w := capGet(t, g, "/api/engine/maxtokens")
	if w.Code != 200 {
		t.Fatalf("GET failed: %d", w.Code)
	}
	var out struct {
		MaxTokens int `json:"max_tokens"`
		Default   int `json:"default"`
	}
	if json.Unmarshal(w.Body.Bytes(), &out) != nil || out.MaxTokens != defaultStepMaxTokens || out.Default != defaultStepMaxTokens {
		t.Fatalf("27: the panel must be able to show the real cap: %s", w.Body.String())
	}
}
