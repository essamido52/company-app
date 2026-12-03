package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func gwKeySet(t *testing.T, g *Gateway, key string) {
	t.Helper()
	k, err := loadMasterKey(g.P)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := encrypt(k, []byte(key))
	if err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	g.settings.GatewayKeyEnc = string(enc)
	g.mu.Unlock()
}

func v1Do(h http.Handler, remote, host, auth string) *httptest.ResponseRecorder {
	req := localReq("GET", "http://"+host+"/v1/models", nil)
	req.RemoteAddr = remote
	if auth != "" {
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

// Loopback stays open (the app itself), a remote client needs the key, and a
// wrong key is refused. /api from a remote host stays forbidden.
func TestGatewayKeyGuardsRemoteClientsOnly(t *testing.T) {
	// A remote client reaches the key check only from an address the owner allowed:
	// a foreign Host is refused before that, by the host guard itself.
	t.Setenv("COMPANYAPP_ALLOW_LAN", "1")
	g := testGW(t)
	h := g.Handler()
	if w := v1Do(h, "127.0.0.1:5000", "127.0.0.1:8787", ""); w.Code == 401 || w.Code == 403 {
		t.Fatalf("loopback blocked: %d %s", w.Code, w.Body.String())
	}
	w := v1Do(h, "192.168.1.9:5000", "192.168.1.5:8787", "")
	if w.Code != 401 || !strings.Contains(w.Body.String(), "مفتاح") {
		t.Fatalf("remote without key: %d %s", w.Code, w.Body.String())
	}
	gwKeySet(t, g, "super-secret-key")
	if w := v1Do(h, "192.168.1.9:5000", "192.168.1.5:8787", "wrong-key"); w.Code != 401 {
		t.Fatalf("wrong key accepted: %d", w.Code)
	}
	if w := v1Do(h, "192.168.1.9:5000", "192.168.1.5:8787", "super-secret-key"); w.Code == 401 || w.Code == 403 {
		t.Fatalf("correct key refused: %d %s", w.Code, w.Body.String())
	}
	if w := v1Do(h, "127.0.0.1:5000", "127.0.0.1:8787", ""); w.Code == 401 {
		t.Fatalf("loopback needs the key: %d", w.Code)
	}
	req := localReq("GET", "http://myhost:8787/api/status", nil)
	req.RemoteAddr = "192.168.1.9:5000"
	req.Header.Set("Authorization", "Bearer super-secret-key")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatalf("remote /api not forbidden: %d", rec.Code)
	}
}

// Setting and clearing the key through the API, with the short-key guard.
func TestGatewayKeyAPI(t *testing.T) {
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerGatewayAuth(mux)
	do := func(body map[string]any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, localReq("POST", "http://127.0.0.1/api/gateway/key", strings.NewReader(string(b))))
		return rec
	}
	if rec := do(map[string]any{"key": "short"}); rec.Code != 400 {
		t.Fatalf("short key accepted: %d", rec.Code)
	}
	if rec := do(map[string]any{"key": "long-enough-key"}); rec.Code != 200 || g.gatewayKey() != "long-enough-key" {
		t.Fatalf("key not stored: %d %q", rec.Code, g.gatewayKey())
	}
	if rec := do(map[string]any{"clear": true}); rec.Code != 200 || g.gatewayKey() != "" {
		t.Fatalf("key not cleared: %d %q", rec.Code, g.gatewayKey())
	}
}

// Regression guard: the real Handler must serve the newer endpoints. Tests that
// build their own mux can pass while the app returns 404 (that happened once),
// so this test asks the actual Handler.
func TestHandlerServesNewEndpoints(t *testing.T) {
	g := testGW(t)
	h := g.Handler()
	for _, p := range []string{"/api/gateway/status", "/api/compress/stats", "/api/skills/library", "/api/skills/injected", "/api/embeddings/status"} {
		req := httptest.NewRequest("GET", "http://127.0.0.1:8787"+p, nil)
		req.RemoteAddr = "127.0.0.1:5555"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s not served by Handler: %d %s", p, rec.Code, rec.Body.String())
		}
	}
	// /v1/embeddings must be routed (not 404) even when it cannot serve
	req := httptest.NewRequest("POST", "http://127.0.0.1:8787/v1/embeddings", strings.NewReader(`{"input":"x"}`))
	req.RemoteAddr = "127.0.0.1:5555"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code == 404 || rec.Code == 405 {
		t.Fatalf("/v1/embeddings not routed: %d", rec.Code)
	}
}

// ownerReq marks a request the way the app's own page does.
func ownerReq(g *Gateway, r *http.Request) *http.Request {
	r.Header.Set("X-Owner-Token", g.ownerToken)
	return r
}
