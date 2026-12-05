package app

// 26: the composite state. The strong model of one account is used up while that
// account's weak model still works, and another account still has a strong model.
// Strong work must go to the other account's strong model (never downgraded to the
// working weak one), and light work must stay on the account whose weak model works
// instead of jumping away.

import (
	"testing"
	"time"
)

func TestCompositeStrongExhaustedWeakStillWorking(t *testing.T) {
	g := testGW(t)
	g.Tiers = []TierRule{{Match: "^m-big", Tier: 1}, {Match: "^m-small", Tier: 9}}
	setup(g,
		[]Provider{
			{ID: "p1", Name: "one", Enabled: true, LimitScope: "model", RotateAccounts: true},
			{ID: "p2", Name: "two", Enabled: true, LimitScope: "model", RotateAccounts: true},
		},
		[]Account{
			{ID: "a1", Provider: "p1", Enabled: true, Key: "k1"},
			{ID: "b1", Provider: "p2", Enabled: true, Key: "k2"},
		},
		map[string][]string{"p1": {"m-big", "m-small"}, "p2": {"m-big"}},
	)
	p1 := provOf(g, "p1")
	// a1's strong model hits its limit; a1's weak model is untouched
	g.setCooldown(p1, Account{ID: "a1", Provider: "p1"}, "m-big", time.Minute, true)

	acc, model, prov := firstUsable(t, g, "auto")
	if prov != "p2" || acc != "b1" || model != "m-big" {
		t.Fatalf("26: strong work must go to the other account's strong model, got %s/%s on %s", acc, model, prov)
	}
	acc, model, prov = firstUsable(t, g, "auto-light")
	if acc != "a1" || model != "m-small" || prov != "p1" {
		t.Fatalf("26: light work must stay on the account whose weak model works, got %s/%s on %s", acc, model, prov)
	}
}
