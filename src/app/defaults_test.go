package app

import "testing"

// Every provider that offers signup must tell the user the steps and what it unlocks,
// so a new free source is always actionable with zero questions.
func TestProvidersHaveSignupSteps(t *testing.T) {
	for _, p := range defaultProviders() {
		if p.ID == "custom" {
			continue // local gateway, nothing to sign up for
		}
		if p.Signup == "" {
			t.Errorf("%s: missing signup link", p.ID)
		}
		if p.Steps == "" {
			t.Errorf("%s: missing signup steps", p.ID)
		}
		if p.Unlocks == "" {
			t.Errorf("%s: missing unlocks description", p.ID)
		}
	}
}
