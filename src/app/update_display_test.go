package app

// The panel must never describe a state that is not true: a finished install is not a
// failure, and the check cadence on screen must be the cadence the loop runs.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSuccessfulSwapReplacesTheOldFailure(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	oldV := Version
	Version = "native-win-43"
	defer func() { Version = oldV }()

	// what a machine looks like after a swap: the failure from before is saved, plus the
	// handoff the exiting process recorded
	at := time.Date(2026, 12, 5, 1, 30, 0, 0, time.Local)
	prev := persisted{
		LastApply:      "فشل التثبيت: context deadline exceeded while reading body",
		LastApplyAt:    at.Add(-4 * time.Hour),
		AppliedVersion: "native-win-43",
		AppliedAt:      at,
	}
	if err := writeJSON(g.P.State(), prev); err != nil {
		t.Fatal(err)
	}
	g.loadState()
	if strings.Contains(g.lastApply, "فشل") {
		t.Fatalf("the stale failure is still on screen: %q", g.lastApply)
	}
	if !strings.Contains(g.lastApply, "اتثبت") || !strings.Contains(g.lastApply, "native-win-43") {
		t.Fatalf("the install was not recorded: %q", g.lastApply)
	}
	if !g.lastApplyAt.Equal(at) {
		t.Fatalf("the install time is %v, want %v", g.lastApplyAt, at)
	}
	if g.appliedVersion != "" {
		t.Fatal("the handoff must be consumed once")
	}

	// a handoff that did not take keeps the honest failure
	g2, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	prev2 := persisted{LastApply: "فشل التثبيت: الشبكة قطعت", AppliedVersion: "native-win-44", AppliedAt: at}
	if err := writeJSON(g2.P.State(), prev2); err != nil {
		t.Fatal(err)
	}
	g2.loadState()
	if !strings.Contains(g2.lastApply, "فشل") {
		t.Fatalf("a swap that did not take must keep its failure: %q", g2.lastApply)
	}
}

// The label on screen must state the real cadence.
func TestAutoUpdateLabelStatesTheRealInterval(t *testing.T) {
	for _, p := range []string{filepath.Join("ui", "index.html"), filepath.Join("..", "..", "native", "zaynox_native.py")} {
		b, err := os.ReadFile(p)
		if err != nil {
			if os.IsNotExist(err) {
				continue // the shell is a sibling folder in the repo, not part of the Go module
			}
			t.Fatalf("read %s: %v", p, err)
		}
		s := string(b)
		i := strings.Index(s, "حدّث تلقائي")
		if i < 0 {
			t.Fatalf("%s has no auto-update label", p)
		}
		label := s[i:]
		if j := strings.IndexAny(label, "\n"); j >= 0 {
			label = label[:j]
		}
		if len(label) > 160 {
			label = label[:160]
		}
		if strings.Contains(label, "كل دقيقة") {
			t.Fatalf("%s still says the check runs every minute: %q", p, label)
		}
		if !strings.Contains(label, "١٥ دقيقة") {
			t.Fatalf("%s does not state the 15-minute cadence: %q", p, label)
		}
	}
}
