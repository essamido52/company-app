package app

// 14: a provider saying "this model is overloaded / at capacity" is pressure on that
// one model, not the account running out of quota. The model cools for a short while,
// another model on the same key serves next, and the account is not marked failed.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBusyModelCoolsTheModelNotTheAccount(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Write([]byte(`{"data":[{"id":"m-big"},{"id":"m-small"}]}`))
			return
		}
		w.WriteHeader(429)
		w.Write([]byte(`{"error":{"message":"The model is overloaded. Please try again later.","type":"overloaded"}}`))
	}))
	defer up.Close()
	g := testGW(t)
	g.Tiers = []TierRule{{Match: "^m-big", Tier: 1}, {Match: "^m-small", Tier: 2}}
	setup(g,
		[]Provider{{ID: "custom", Name: "custom", BaseURL: "{base_url}", Enabled: true, LimitScope: "account", RotateAccounts: true}},
		[]Account{{ID: "a1", Provider: "custom", Label: "k1", Key: "good", Enabled: true, Extra: map[string]string{"base_url": up.URL + "/v1"}}},
		map[string][]string{"custom": {"m-big", "m-small"}})

	p := provOf(g, "custom")
	acc := Account{ID: "a1", Provider: "custom"}
	reason := g.classify(candidate{Prov: p, Acc: acc, Model: "m-big"}, 429, http.Header{}, `{"error":{"message":"The model is overloaded"}}`)
	if reason != "busy" {
		t.Fatalf("14: an overloaded answer must be classified busy, got %q", reason)
	}
	// the model is cooled, briefly, and only that model
	d := g.coolUntil(p, acc, "m-big").Sub(g.now())
	if d <= 0 || d > 2*time.Minute {
		t.Fatalf("14: the busy model must cool for a short while, got %v", d)
	}
	if d := g.coolUntil(p, acc, "m-small").Sub(g.now()); d > 0 {
		t.Fatalf("14: the other model on the same key must stay usable, it is cooled for %v", d)
	}
	// and the account is not treated as having hit its quota
	st := g.acc["a1"]
	if st != nil && st.Failures > 0 {
		t.Fatalf("14: a busy model must not count as an account failure, failures=%d", st.Failures)
	}
	// the real list the router would walk puts the other model first now
	if a, m, _ := firstUsable(t, g, "auto"); a != "a1" || m != "m-small" {
		t.Fatalf("14: the next attempt must be the other model on the same key, got %s/%s", a, m)
	}
}

func TestBusySignalDoesNotSwallowRealQuotaLimits(t *testing.T) {
	for _, body := range []string{
		`{"error":{"message":"Rate limit reached for gpt-4. Please try again later."}}`,
		`{"error":{"message":"You exceeded your current quota"}}`,
		`{"error":{"message":"RATE_LIMIT_EXCEEDED"}}`,
	} {
		if busyModelSignal(body) {
			t.Fatalf("14: a plain quota limit must not read as model pressure: %s", body)
		}
	}
	for _, body := range []string{
		`{"error":{"message":"The model is overloaded"}}`,
		`{"error":{"message":"Service at capacity, retry"}}`,
		`{"error":{"message":"model is busy"}}`,
	} {
		if !busyModelSignal(body) {
			t.Fatalf("14: this is model pressure and must be detected: %s", body)
		}
	}
}
