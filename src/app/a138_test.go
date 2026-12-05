package app

// 138: the owner's ratings feed the router. A rating is what he felt about one
// answer, so it is stored with the model that produced that answer, and the
// average per model becomes a small tiebreaker inside the same tier. It can
// reorder two equally capable models and nothing more: a weaker model never
// jumps ahead of a stronger one because the owner liked it.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeRatings(t *testing.T, g *Gateway, entries ...feedbackEntry) {
	t.Helper()
	if err := os.MkdirAll(g.P.Data(), 0o755); err != nil {
		t.Fatal(err)
	}
	var b []byte
	for _, e := range entries {
		line, _ := json.Marshal(e)
		b = append(append(b, line...), '\n')
	}
	if err := os.WriteFile(filepath.Join(g.P.Data(), "feedback.jsonl"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func order(g *Gateway, kind string) []string {
	var out []string
	for _, c := range g.candidates(kind) {
		out = append(out, c.Model)
	}
	return out
}

// Ratings move a model inside its own tier, and the tier still wins.
func TestTasteReordersInsideTierOnly(t *testing.T) {
	g := testGW(t)
	g.Tiers = []TierRule{{Match: "^m-mid", Tier: 1}, {Match: "^m-weak", Tier: 2}}
	setup(g,
		[]Provider{{ID: "custom", Name: "custom", BaseURL: "{base_url}", Enabled: true, LimitScope: "model", RotateAccounts: true}},
		[]Account{{ID: "a1", Provider: "custom", Key: "k", Enabled: true}},
		map[string][]string{"custom": {"m-mid-a", "m-mid-b", "m-weak"}},
	)
	before := order(g, "auto")
	if len(before) != 3 || before[0] != "m-mid-a" || before[2] != "m-weak" {
		t.Fatalf("without ratings the first model of the tier leads, got %v", before)
	}

	// one bad click is not a taste
	writeRatings(t, g, feedbackEntry{Rating: 5, Model: "m-mid-b"})
	if got := order(g, "auto"); got[0] != "m-mid-a" {
		t.Fatalf("a single rating must not move anything, got %v", got)
	}

	// two good ratings for the second model of the same tier put it first
	writeRatings(t, g,
		feedbackEntry{Rating: 5, Model: "m-mid-b"},
		feedbackEntry{Rating: 5, Model: "m-mid-b"},
	)
	got := order(g, "auto")
	if got[0] != "m-mid-b" {
		t.Fatalf("two 5s for m-mid-b should put it first inside its tier, got %v", got)
	}
	if got[len(got)-1] != "m-weak" {
		t.Fatalf("the weaker tier still comes last, got %v", got)
	}

	// even a pile of 5s for a weaker model never lifts it over a stronger tier
	writeRatings(t, g,
		feedbackEntry{Rating: 5, Model: "m-weak"},
		feedbackEntry{Rating: 5, Model: "m-weak"},
		feedbackEntry{Rating: 5, Model: "m-weak"},
		feedbackEntry{Rating: 5, Model: "m-weak"},
	)
	got = order(g, "auto")
	if got[len(got)-1] != "m-weak" {
		t.Fatalf("taste must never move a weaker tier ahead, got %v", got)
	}
	if got[0] != "m-mid-a" && got[0] != "m-mid-b" {
		t.Fatalf("a strong tier model still leads, got %v", got)
	}
}

// The average is what counts: a model rated 1,1 falls behind its equal, and the
// value stays inside -1..+1 whatever the count.
func TestTasteValueFromAverage(t *testing.T) {
	g := testGW(t)
	writeRatings(t, g,
		feedbackEntry{Rating: 1, Model: "m-x"},
		feedbackEntry{Rating: 1, Model: "m-x"},
		feedbackEntry{Rating: 5, Model: "m-y"},
		feedbackEntry{Rating: 5, Model: "m-y"},
	)
	taste := g.modelTaste()
	if taste["m-x"] != -1 {
		t.Fatalf("two 1s should read -1, got %v", taste["m-x"])
	}
	if taste["m-y"] != 1 {
		t.Fatalf("two 5s should read +1, got %v", taste["m-y"])
	}
	if _, ok := taste["m-unknown"]; ok {
		t.Fatal("a model with no ratings has no taste entry")
	}
}

// Rating a project records which model answered last in that project, taken from
// the real call log, so the rating lands on the model he actually saw.
func TestFeedbackRecordsTheAnsweringModel(t *testing.T) {
	g := testGW(t)
	g.recordCallFull(reqRec{Model: "m-last", Project: "proj1", Status: 200})
	g.recordCallFull(reqRec{Model: "m-other", Project: "proj2", Status: 200})

	w := call(g, "/api/feedback", map[string]any{"rating": 5, "project": "proj1", "note": "حلو"})
	if w.Code != 200 {
		t.Fatalf("rating post failed: %d %s", w.Code, w.Body.String())
	}
	b, err := os.ReadFile(filepath.Join(g.P.Data(), "feedback.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var e feedbackEntry
	if err := json.Unmarshal(b[:len(b)-1], &e); err != nil {
		t.Fatalf("stored line is not a feedback entry: %v", err)
	}
	if e.Model != "m-last" {
		t.Fatalf("the rating must carry the model that answered in that project, got %q", e.Model)
	}
	if e.Rating != 5 || e.Project != "proj1" {
		t.Fatalf("the rest of the entry must survive, got %+v", e)
	}
	// and that entry is enough on its own: one rating, still no taste
	if _, ok := g.modelTaste()["m-last"]; ok {
		t.Fatal("one rating must not create a taste value")
	}
}
