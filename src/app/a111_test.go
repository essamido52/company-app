package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAccountCapWarnsButNeverBlocks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":"m-1"}]}`))
	}))
	defer srv.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "custom", Name: "Custom", Enabled: true, BaseURL: srv.URL}}, nil, map[string][]string{})

	// no cap recorded: no warning, nothing invented
	w := call(g, "/api/account/add", map[string]any{"Provider": "custom", "Key": "k1"})
	if w.Code != 200 || strings.Contains(w.Body.String(), "تحذير") {
		t.Fatalf("no cap recorded, no warning: %d %s", w.Code, w.Body.String())
	}
	if w = call(g, "/api/provider/account-limit", map[string]any{"provider": "custom", "max": 1}); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	w = call(g, "/api/account/add", map[string]any{"Provider": "custom", "Key": "k2"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), "تحذير") || !strings.Contains(w.Body.String(), "حد أقصى 1") {
		t.Fatalf("over the recorded cap must warn: %d %s", w.Code, w.Body.String())
	}
	if len(g.Accounts) != 2 {
		t.Fatalf("a warning must not block the add: %d accounts", len(g.Accounts))
	}
	// the cap survives a restart of the gateway object (file), and 0 removes it
	if g.accountLimits()["custom"] != 1 {
		t.Fatal("cap not saved")
	}
	call(g, "/api/provider/account-limit", map[string]any{"provider": "custom", "max": 0})
	if len(g.accountLimits()) != 0 {
		t.Fatal("0 must clear the cap")
	}
	// bad input and no owner token
	if w = call(g, "/api/provider/account-limit", map[string]any{"provider": "nope", "max": 2}); w.Code != 400 {
		t.Fatalf("unknown provider: %d", w.Code)
	}
	r := localReq("POST", "http://127.0.0.1/api/provider/account-limit", strings.NewReader(`{"provider":"custom","max":3}`))
	w2 := httptest.NewRecorder()
	g.Handler().ServeHTTP(w2, r)
	if w2.Code != 403 {
		t.Fatalf("setting a cap needs the owner token: %d", w2.Code)
	}
	if !looksLikeAccountCap("Too many accounts for this IP") || looksLikeAccountCap("rate limit exceeded") {
		t.Fatal("account-cap phrase detection wrong")
	}
}
