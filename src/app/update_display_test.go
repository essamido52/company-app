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

// The panel must state the cadence the app is really keeping and which path is running,
// instead of one fixed sentence that goes stale the moment the interval is adjustable.
func TestAutoUpdateLabelStatesTheRealInterval(t *testing.T) {
	html, err := os.ReadFile(filepath.Join("ui", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(html)
	for _, want := range []string{`id="ualbl"`, `id="uev"`, `id="updmode"`, `value="5"`, `value="15"`, `value="30"`, `value="60"`, "updCadence(i)", "i.check_every", "i.check_mode", "/api/update/interval"} {
		if !strings.Contains(s, want) {
			t.Fatalf("the settings page is missing %s", want)
		}
	}
	if strings.Contains(s, "كل ١٥ دقيقة تقريبًا") {
		t.Fatal("the page still hardcodes a cadence the app may not be keeping")
	}
	if _, err := os.Stat(filepath.Join("..", "..", "native", "zaynox_native.py")); err != nil {
		if !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return // the shell is a sibling folder in the repo, not part of the Go module
	}
	// z235: نص موحّد النهايات عشان المقارنة تعدي على ويندوز (CRLF) زي لينكس
	q := readRepoText(t, "..", "..", "native", "zaynox_native.py")
	for _, want := range []string{"everyBox", "modeLbl", "check_every", "check_mode", "/api/update/interval"} {
		if !strings.Contains(q, want) {
			t.Fatalf("the native settings page is missing %s", want)
		}
	}
	if strings.Contains(q, "كل ١٥ دقيقة تقريبًا") {
		t.Fatal("the native shell still hardcodes a cadence the app may not be keeping")
	}
}
