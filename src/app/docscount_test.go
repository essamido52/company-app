package app

// One number everywhere: every card on the features page has a docs entry, so the
// docs page can never show a smaller count than the features page.

import "testing"

func TestDocsCoverEveryCardOneToOne(t *testing.T) {
	cards := 0
	keys := map[string]bool{}
	for _, grp := range featureCatalog() {
		for _, c := range grp.Cards {
			cards++
			if keys[c.Key] {
				t.Fatalf("duplicate feature key %q", c.Key)
			}
			keys[c.Key] = true
		}
	}
	entries := 0
	for _, dg := range docsCatalog("http://127.0.0.1:8787") {
		for _, e := range dg.Entries {
			entries++
			if !keys[e.Key] {
				t.Fatalf("docs entry %q is not a feature card", e.Key)
			}
		}
	}
	if cards != entries {
		t.Fatalf("features page has %d cards, docs have %d entries: the two numbers must match", cards, entries)
	}
	if cards != 29 {
		t.Logf("note: the card count is now %d (was 29 when this was written)", cards)
	}
}
