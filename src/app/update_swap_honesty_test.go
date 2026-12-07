package app

import (
	"strings"
	"testing"
)

// The exact lie the owner saw: the panel said "اتثبت native-win-74 ويعمل restart", the
// process came back up on native-win-65, and the panel kept saying "اتثبت" while the
// sidebar showed 65. A swap that did not take must say so, and point at the swap log.
func TestSwapThatDidNotTakeSaysSoInThePanel(t *testing.T) {
	oldV := Version
	Version = "native-win-65"
	defer func() { Version = oldV }()
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g.appliedVersion = "native-win-74"
	g.lastApply = "اتجهزت native-win-74 وبيتم التبديل — البرنامج بيقفل ويرجع يفتح"
	g.reconcileInstall()
	g.mu.Lock()
	got, applied := g.lastApply, g.appliedVersion
	g.mu.Unlock()
	if strings.Contains(got, "اتثبت") {
		t.Fatalf("the old build must not claim the new one was installed: %q", got)
	}
	if !strings.Contains(got, "native-win-65") || !strings.Contains(got, "native-win-74") {
		t.Fatalf("the line must name both the running and the handed-off version: %q", got)
	}
	if !strings.Contains(got, "فشل التبديل") {
		t.Fatalf("the line must say the swap failed, not leave the old success: %q", got)
	}
	if !strings.Contains(got, "swap.log") {
		t.Fatalf("the line must point at the swap log: %q", got)
	}
	if applied != "" {
		t.Fatal("the handoff must be cleared once judged")
	}
}

// And the hand-off itself must not be called an install before the helper has run.
func TestApplyWordingDoesNotClaimInstallBeforeSwap(t *testing.T) {
	for _, f := range []string{"update.go"} {
		b := mustRead(t, f)
		for _, bad := range []string{
			`"اتثبت "+info.Latest+" وبيتعمل restart"`,
			`"اتثبت "+info.Latest+" الساعة `,
		} {
			if strings.Contains(b, bad) {
				t.Fatalf("%s still records an install before the swap ran: %s", f, bad)
			}
		}
	}
}
