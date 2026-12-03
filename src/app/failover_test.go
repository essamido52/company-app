package app

// The two failover rules the owner agreed: a limit that is per account moves to
// the next account of the same provider, a limit that is per model moves to the
// next model on the same account first. And nothing ever drops to a weaker model
// silently: the run stops with an Arabic message that names what is missing.

import (
	"testing"
	"time"
)

func provOf(g *Gateway, id string) Provider {
	for _, p := range g.Providers {
		if p.ID == id {
			return p
		}
	}
	return Provider{}
}

// A per-model provider cools the model only: the same account stays usable for
// its other models, which is what puts "next model on the same account" first.
func TestPerModelLimitCoolsOnlyThatModel(t *testing.T) {
	g := testGW(t)
	setup(g,
		[]Provider{
			{ID: "gmodel", Name: "per model", Enabled: true, LimitScope: "model", RotateAccounts: true},
			{ID: "gacct", Name: "per account", Enabled: true, LimitScope: "account", RotateAccounts: true},
		},
		[]Account{
			{ID: "a1", Provider: "gmodel", Enabled: true, Key: "k1"},
			{ID: "a2", Provider: "gmodel", Enabled: true, Key: "k2"},
			{ID: "a3", Provider: "gacct", Enabled: true, Key: "k3"},
		},
		map[string][]string{"gmodel": {"m-big", "m-mid"}, "gacct": {"m-other"}},
	)
	g.setCooldown(provOf(g, "gmodel"), Account{ID: "a1", Provider: "gmodel"}, "m-big", time.Minute, true)
	g.mu.Lock()
	_, modelCooled := g.cool["model:a1|m-big"]
	_, acctCooled := g.cool["acct:a1"]
	g.mu.Unlock()
	if !modelCooled {
		t.Fatal("a per-model limit must cool that model")
	}
	if acctCooled {
		t.Fatal("a per-model limit must NOT cool the whole account: the next model on it is the first fallback")
	}
}

func TestPerAccountLimitCoolsTheWholeAccount(t *testing.T) {
	g := testGW(t)
	setup(g,
		[]Provider{{ID: "gacct", Name: "per account", Enabled: true, LimitScope: "account", RotateAccounts: true}},
		[]Account{
			{ID: "a1", Provider: "gacct", Enabled: true, Key: "k1"},
			{ID: "a2", Provider: "gacct", Enabled: true, Key: "k2"},
		},
		map[string][]string{"gacct": {"m-big", "m-mid"}},
	)
	g.setCooldown(provOf(g, "gacct"), Account{ID: "a1", Provider: "gacct"}, "m-big", time.Minute, false)
	g.mu.Lock()
	_, acctCooled := g.cool["acct:a1"]
	_, modelCooled := g.cool["model:a1|m-big"]
	g.mu.Unlock()
	if !acctCooled {
		t.Fatal("a per-account limit must cool the account")
	}
	if modelCooled {
		t.Fatal("a per-account limit is not a model limit")
	}
}

// After a per-account limit, every model of that account is out (the next
// account is used). After a per-model limit, only that model is out, so the next
// model on the same account is tried first.
func TestCoolUntilFollowsTheLimitScope(t *testing.T) {
	g := testGW(t)
	acctProv := Provider{ID: "gacct", Enabled: true, LimitScope: "account", RotateAccounts: true}
	modelProv := Provider{ID: "gmodel", Enabled: true, LimitScope: "model", RotateAccounts: true}
	a1 := Account{ID: "a1", Provider: "gacct", Enabled: true, Key: "k1"}
	a2 := Account{ID: "a2", Provider: "gmodel", Enabled: true, Key: "k2"}
	g.setCooldown(acctProv, a1, "m-big", time.Minute, false)
	g.setCooldown(modelProv, a2, "m-big", time.Minute, true)
	if !g.coolUntil(acctProv, a1, "m-mid").After(g.now()) {
		t.Fatal("an account limit must take the whole account out, including its other models")
	}
	if g.coolUntil(modelProv, a2, "m-mid").After(g.now()) {
		t.Fatal("a model limit must leave the other models of the same account usable")
	}
	if !g.coolUntil(modelProv, a2, "m-big").After(g.now()) {
		t.Fatal("the limited model itself must be out")
	}
}
