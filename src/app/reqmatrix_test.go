package app

// Tests for the requirement matrix rows that had no test: provider and account
// switching, and the Puter account rotation the defaults turn on.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A04b: when every account of one provider is limited, the next provider serves.
func TestEveryAccountLimitedMovesToTheNextProvider(t *testing.T) {
	limited := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models" || r.URL.Path == "/v1/models" {
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "deepseek-v3"}}})
			return
		}
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(429)
		w.Write([]byte(`{"error":{"message":"rate limited"}}`))
	}))
	defer limited.Close()
	good := httptest.NewServer(ok("qwen3-coder-480b"))
	defer good.Close()

	g := testGW(t)
	setup(g, []Provider{
		{ID: "pa", BaseURL: limited.URL, Enabled: true, LimitScope: "account", RotateAccounts: true, CooldownSec: 60},
		{ID: "pb", BaseURL: good.URL, Enabled: true, LimitScope: "model", RotateAccounts: true, CooldownSec: 60},
	}, []Account{
		{ID: "a1", Provider: "pa", Label: "A1", Key: "K1", Enabled: true},
		{ID: "a2", Provider: "pa", Label: "A2", Key: "K2", Enabled: true},
		{ID: "b1", Provider: "pb", Label: "B1", Key: "K3", Enabled: true},
	}, map[string][]string{"pa": {"deepseek-v3"}, "pb": {"qwen3-coder-480b"}})

	w := post(g, "auto", false)
	if w.Code != 200 {
		t.Fatalf("the request must be served by the next provider: %d %s", w.Code, w.Body.String())
	}
	if body := w.Body.String(); !strings.Contains(body, "qwen3-coder-480b") {
		t.Fatalf("the answer did not come from provider B: %s", body)
	}
}

// A05b: after a model is exhausted on one account, the next account is tried, and
// then the next provider.
func TestModelLimitWalksAccountThenProvider(t *testing.T) {
	var hits []string
	one := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.Header.Get("Authorization"))
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(429)
		w.Write([]byte(`{"error":{"message":"rate limited"}}`))
	}))
	defer one.Close()
	good := httptest.NewServer(ok("qwen3-coder-480b"))
	defer good.Close()

	g := testGW(t)
	setup(g, []Provider{
		{ID: "p1", BaseURL: one.URL, Enabled: true, LimitScope: "model", RotateAccounts: true, CooldownSec: 60},
		{ID: "p2", BaseURL: good.URL, Enabled: true, LimitScope: "model", RotateAccounts: true, CooldownSec: 60},
	}, []Account{
		{ID: "a1", Provider: "p1", Label: "A1", Key: "K1", Enabled: true},
		{ID: "a2", Provider: "p1", Label: "A2", Key: "K2", Enabled: true},
		{ID: "b1", Provider: "p2", Label: "B1", Key: "K3", Enabled: true},
	}, map[string][]string{"p1": {"deepseek-v3"}, "p2": {"qwen3-coder-480b"}})

	w := post(g, "auto", false)
	if w.Code != 200 {
		t.Fatalf("the next provider must serve after both accounts: %d %s", w.Code, w.Body.String())
	}
	if len(hits) < 2 {
		t.Fatalf("both accounts of the first provider must be tried before moving on, saw %d", len(hits))
	}
}

// A02b: the defaults turn rotation on for Puter, and both of its accounts are in
// the rotation list, so a limited one hands over to the next.
func TestPuterAccountsRotate(t *testing.T) {
	var puter *Provider
	for _, p := range defaultProviders() {
		if p.ID == "puter" {
			pp := p
			puter = &pp
		}
	}
	if puter == nil {
		t.Fatal("the Puter provider is missing from the defaults")
	}
	if !puter.RotateAccounts {
		t.Fatal("Puter must rotate between its accounts by default")
	}
	g := testGW(t)
	setup(g, []Provider{*puter}, []Account{
		{ID: "u1", Provider: "puter", Label: "U1", Key: "T1", Enabled: true},
		{ID: "u2", Provider: "puter", Label: "U2", Key: "T2", Enabled: true},
	}, map[string][]string{"puter": {"gpt-4o-mini"}})
	accs := g.usableAccounts(*puter)
	if len(accs) != 2 {
		t.Fatalf("both Puter accounts must be in the rotation, got %d", len(accs))
	}
	// and a limited first account leaves the second one usable
	g.setCooldown(*puter, accs[0], "gpt-4o-mini", time.Minute, true)
	if !g.coolUntil(*puter, accs[0], "gpt-4o-mini").After(g.now()) {
		t.Fatal("the limited account must be cooling down")
	}
	if g.coolUntil(*puter, accs[1], "gpt-4o-mini").After(g.now()) {
		t.Fatal("the second Puter account must still be usable")
	}
}
