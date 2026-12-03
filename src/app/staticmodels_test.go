package app

import (
	"strings"
	"testing"
)

// A provider with static_models must end up in the model cache, otherwise the
// account reports success and the next chat says "no model available".
func TestAddAccountWithStaticModelsRegistersThem(t *testing.T) {
	g := testGW(t)
	p := Provider{ID: "staticprov", Name: "Static", Enabled: true, StaticModels: []string{"m-one", "m-two"}}
	acc, msg, count, err := g.addAccount(p, "lbl", "key-123", nil)
	if err != nil {
		t.Fatalf("addAccount: %v", err)
	}
	if acc.Provider != "staticprov" {
		t.Fatalf("account provider %q", acc.Provider)
	}
	if count != 2 {
		t.Fatalf("expected 2 static models counted, got %d", count)
	}
	if !strings.Contains(msg, "القائمة الثابتة") {
		t.Fatalf("message must say the models are static and unchecked, got %q", msg)
	}
	got := g.Models["staticprov"]
	if len(got) != 2 {
		t.Fatalf("models not registered: %v", got)
	}
	seen := map[string]bool{}
	for _, m := range got {
		seen[m] = true
	}
	if !seen["m-one"] || !seen["m-two"] {
		t.Fatalf("wrong models registered: %v", got)
	}
}
