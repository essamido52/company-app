package app

// The ladder is only real if the engine actually walks it. This test drives the
// real engine through two bad attempts and watches the rung change: a build error
// keeps the builder, and a failing test after it moves the work to the reviewer.

import (
	"strings"
	"sync/atomic"
	"testing"
)

const brokenBuildCode = goMod + "=== FILE: calc.go ===\npackage x\n\nfunc Add(a, b int) int {\n\treturn a +\n}\n=== END ===\n"

const failingTestCode = goMod + "=== FILE: calc.go ===\npackage x\n\nfunc Add(a, b int) int {\n\treturn a + b\n}\n=== END ===\n=== FILE: calc_test.go ===\npackage x\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(2, 3) != 6 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n=== END ===\n"

func TestLadderStepRoles(t *testing.T) {
	g, e := engGW(t, buildLLM(nil))
	_ = g
	cases := []struct {
		level int
		role  string
		hint  string
	}{
		{lvlBuilder, "فريق البناء", "auto-build"},
		{lvlReviewer, "فريق المراجعة", "auto-build"},
		{lvlTeamSupervisor, "مشرف الفريق", "auto-strong"},
		{lvlGeneralSupervisor, "المشرف العام", "auto-strong"},
		{lvlMaestro, "المدير", "auto-strong"},
	}
	for _, c := range cases {
		role, hint := e.ladderStep(c.level)
		if role != c.role || hint != c.hint {
			t.Fatalf("level %d: (%q,%q), want (%q,%q)", c.level, role, hint, c.role, c.hint)
		}
	}
}

func TestEngineWalksTheLadderOnRepeatedFailures(t *testing.T) {
	var builds int32
	llm := buildLLM(func(sys, user string) (string, bool) {
		if strings.Contains(sys, "مشرف") || strings.Contains(sys, "مدير") {
			return "", false
		}
		n := atomic.AddInt32(&builds, 1)
		switch n {
		case 1:
			return brokenBuildCode, true
		case 2:
			return failingTestCode, true
		}
		return "", false
	})
	g, e := engGW(t, llm)
	setupProject(t, g, "calc")
	call(g, "/api/spec/approve", map[string]string{"project": "calc"})
	if w := call(g, "/api/plan/generate", map[string]string{"project": "calc"}); w.Code != 200 {
		t.Fatalf("plan %d %s", w.Code, w.Body)
	}
	if err := e.Start("calc"); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, "calc", "done", "blocked")

	evs, err := e.Events("calc", 0, 400)
	if err != nil {
		t.Fatal(err)
	}
	var sawBuilder, sawEscalationToReviewer bool
	for _, ev := range evs {
		if ev.Role == "فريق البناء" {
			sawBuilder = true
		}
		if strings.Contains(ev.Text, "تصعيد") && strings.Contains(ev.Text, "فريق المراجعة") {
			sawEscalationToReviewer = true
		}
	}
	if !sawBuilder {
		t.Fatalf("the builder never ran; events: %s", eventTexts(evs))
	}
	if !sawEscalationToReviewer {
		t.Fatalf("no escalation to the reviewer after a failing test; events: %s", eventTexts(evs))
	}
}

// eventTexts prints the events for a failure message, newest last.
func eventTexts(evs []Event) string {
	var b strings.Builder
	for _, ev := range evs {
		b.WriteString(ev.Role + "/" + ev.Kind + ": " + trunc(ev.Text, 80) + " | ")
	}
	return b.String()
}
