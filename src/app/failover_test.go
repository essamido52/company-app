package app

// The two failover rules the owner agreed: a limit that is per account moves to
// the next account of the same provider, a limit that is per model moves to the
// next model on the same account first. And nothing ever drops to a weaker model
// silently: the run stops with an Arabic message that names what is missing.

import (
	"encoding/json"
	"strings"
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
	_, modelCooled := g.cool["model:a1|m-big"]
	_, acctCooled := g.cool["acct:a1"]
	g.mu.Unlock()
	if modelCooled {
		t.Fatal("a per-account limit must cool the whole account, not one model")
	}
	if !acctCooled {
		t.Fatal("a per-account limit must cool the account")
	}
}

func TestCoolUntilFollowsTheLimitScope(t *testing.T) {
	g := testGW(t)
	setup(g,
		[]Provider{{ID: "gacct", Name: "per account", Enabled: true, LimitScope: "account"}},
		[]Account{{ID: "a1", Provider: "gacct", Enabled: true, Key: "k1"}},
		map[string][]string{"gacct": {"m-big"}},
	)
	p := provOf(g, "gacct")
	a := Account{ID: "a1", Provider: "gacct"}
	g.setCooldown(p, a, "m-big", time.Minute, false)
	if !g.now().Before(g.coolUntil(p, a, "m-big")) {
		t.Fatal("coolUntil must report the account cooldown")
	}
	if !g.now().Before(g.coolUntil(p, a, "m-other")) {
		t.Fatal("an account-wide limit must also block the account's other models")
	}
}

// rule one: a per-account limit exhausts every model of this account before the
// next account is tried.
func TestPerAccountOrderExhaustsThisAccountFirst(t *testing.T) {
	g := testGW(t)
	g.Tiers = []TierRule{{Match: "^m", Tier: 1}}
	setup(g,
		[]Provider{{ID: "p1", Name: "one", Enabled: true, LimitScope: "account", RotateAccounts: true}},
		[]Account{
			{ID: "a1", Provider: "p1", Enabled: true, Key: "k1"},
			{ID: "a2", Provider: "p1", Enabled: true, Key: "k2"},
		},
		map[string][]string{"p1": {"m-big", "m-mid"}},
	)
	cs := g.candidates("auto")
	if len(cs) != 4 {
		t.Fatalf("expected 4 candidates, got %d", len(cs))
	}
	if cs[0].Acc.ID != "a1" || cs[1].Acc.ID != "a1" {
		t.Fatalf("per-account order must use both models of a1 first, got %s/%s", cs[0].Acc.ID, cs[1].Acc.ID)
	}
	if cs[2].Acc.ID != "a2" {
		t.Fatalf("the second account comes after the first account is exhausted, got %s", cs[2].Acc.ID)
	}
}

// rule two: a per-model limit puts the next strongest model of the same account
// before the next account.
func TestPerModelOrderPrefersNextModelOnSameAccount(t *testing.T) {
	g := testGW(t)
	g.Tiers = []TierRule{{Match: "^m-big", Tier: 1}, {Match: "^m-mid", Tier: 2}}
	setup(g,
		[]Provider{{ID: "p1", Name: "one", Enabled: true, LimitScope: "model", RotateAccounts: true}},
		[]Account{
			{ID: "a1", Provider: "p1", Enabled: true, Key: "k1"},
			{ID: "a2", Provider: "p1", Enabled: true, Key: "k2"},
		},
		map[string][]string{"p1": {"m-big", "m-mid"}},
	)
	cs := g.candidates("auto")
	if len(cs) != 4 {
		t.Fatalf("expected 4 candidates, got %d", len(cs))
	}
	if cs[0].Model != "m-big" || cs[0].Acc.ID != "a1" {
		t.Fatalf("strongest model of the first account must be first, got %s on %s", cs[0].Model, cs[0].Acc.ID)
	}
	// with the model cooled, the same account's next model is next in line
	g.setCooldown(provOf(g, "p1"), Account{ID: "a1", Provider: "p1"}, "m-big", time.Minute, true)
	var first Usable
	for _, c := range g.candidates("auto") {
		if g.now().Before(g.coolUntil(c.Prov, c.Acc, c.Model)) {
			continue
		}
		first = Usable{Acc: c.Acc.ID, Model: c.Model}
		break
	}
	if first.Acc != "a1" || first.Model != "m-mid" {
		t.Fatalf("per-model failover must stay on a1 for its next model, got %s/%s", first.Acc, first.Model)
	}
}

type Usable struct{ Acc, Model string }

// no silent downgrade: when only medium models exist, a strong request stops
// with an empty list instead of quietly running on a weaker model.
func TestNoDowngradeForStrongRequests(t *testing.T) {
	g := testGW(t)
	g.Tiers = []TierRule{{Match: "^mid", Tier: 3}}
	setup(g,
		[]Provider{{ID: "p1", Name: "one", Enabled: true, LimitScope: "model"}},
		[]Account{{ID: "a1", Provider: "p1", Enabled: true, Key: "k1"}},
		map[string][]string{"p1": {"mid-one"}},
	)
	if cs := g.candidates("auto-strong"); len(cs) != 0 {
		t.Fatalf("auto-strong must not downgrade to a medium model, got %d candidates", len(cs))
	}
	if cs := g.candidates("auto"); len(cs) != 0 {
		t.Fatalf("auto must not downgrade to tier 3, got %d candidates", len(cs))
	}
	// the build team may still use the medium band on purpose
	if cs := g.candidates("auto-build"); len(cs) != 1 {
		t.Fatalf("auto-build may use medium models, got %d candidates", len(cs))
	}
}

// the stop message names the missing capability in Arabic instead of blaming the
// accounts.
func TestStopMessageNamesTheMissingCapability(t *testing.T) {
	g := testGW(t)
	g.Tiers = []TierRule{{Match: "^mid", Tier: 3}}
	setup(g,
		[]Provider{{ID: "p1", Name: "one", Enabled: true, LimitScope: "model"}},
		[]Account{{ID: "a1", Provider: "p1", Enabled: true, Key: "k1"}},
		map[string][]string{"p1": {"mid-one"}},
	)
	w := post(g, "auto-strong", false)
	if w.Code != 503 {
		t.Fatalf("expected 503, got %d", w.Code)
	}
	var body struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	json.Unmarshal(w.Body.Bytes(), &body)
	msg := body.Error.Message
	if !strings.Contains(msg, "موديل قوي") {
		t.Fatalf("the stop message must name the missing capability, got %q", msg)
	}
	if strings.Contains(msg, "ضيف حساب") {
		t.Fatalf("the stop message must not blame the accounts, got %q", msg)
	}
}
