package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 235: before anything is decided, every proposal has to say what gets better
// and what else is touched, and the program must stop there: it never edits the
// code it reviewed.
func TestSelfReviewExplainsGainAndImpactAndStops(t *testing.T) {
	g := testGW(t)
	dir := t.TempDir()
	src := "package demo\n\n// TODO: finish this\nfunc Boom() {\n\tpanic(\"x\")\n}\n"
	file := filepath.Join(dir, "demo.go")
	if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(file)
	sum := sha256.Sum256(before)

	props, files, err := g.selfReviewRun("demo", dir)
	if err != nil {
		t.Fatal(err)
	}
	if files != 1 || len(props) < 2 {
		t.Fatalf("files=%d proposals=%d, want the two violations", files, len(props))
	}
	for _, p := range props {
		if strings.TrimSpace(p.Gain) == "" {
			t.Fatalf("%s: no gain line, the owner cannot know what improves", p.Rule)
		}
		if strings.TrimSpace(p.Impact) == "" || !strings.Contains(p.Impact, "demo.go") {
			t.Fatalf("%s: impact line %q does not name the file it touches", p.Rule, p.Impact)
		}
		if strings.TrimSpace(p.Proposal) == "" || strings.TrimSpace(p.Evidence) == "" {
			t.Fatalf("%s: a proposal with no evidence or no change", p.Rule)
		}
	}
	after, _ := os.ReadFile(file)
	if sha256.Sum256(after) != sum {
		t.Fatalf("the review edited the file it reviewed")
	}

	body, _ := json.Marshal(map[string]any{"id": props[0].ID, "action": "approve", "note": "اتفقنا"})
	w := httptest.NewRecorder()
	g.handleSelfReviewDecide(w, localReq("POST", "http://127.0.0.1/api/selfreview/decide", bytes.NewReader(body)))
	if w.Code != 200 {
		t.Fatalf("decide answered %d: %s", w.Code, w.Body.String())
	}
	store := g.loadSelfReview()
	if store.Decisions[props[0].ID].Status != "approved" {
		t.Fatalf("decision not recorded: %+v", store.Decisions)
	}
	after, _ = os.ReadFile(file)
	if sha256.Sum256(after) != sum {
		t.Fatalf("approving a proposal edited the code, it must stay a normal edit by Mo")
	}
	if !strings.Contains(g.loadSelfReview().Decisions[props[0].ID].Note, "اتفقنا") {
		t.Fatalf("the note he wrote is not kept")
	}
}
