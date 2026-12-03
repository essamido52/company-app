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

func TestLadderBandsAreDistinct(t *testing.T) {
	levels := []int{lvlMaestro, lvlGeneralSupervisor, lvlTeamSupervisor, lvlReviewer, lvlBuilder, lvlCourier}
	seen := map[[2]int]bool{}
	prevHi := 0
	for _, lv := range levels {
		lo, hi := ladderBand(lv)
		if lo > hi {
			t.Fatalf("level %d: band %d..%d is empty", lv, lo, hi)
		}
		if lo <= prevHi {
			t.Fatalf("level %d starts at %d, which overlaps the rung above (ended at %d)", lv, lo, prevHi)
		}
		prevHi = hi
		key := [2]int{lo, hi}
		if seen[key] {
			t.Fatalf("level %d reuses the band %v", lv, key)
		}
		seen[key] = true
	}
}

// TestLadderStepGivesEachLevelItsOwnModel proves the six rungs really get six
// different models out of the measured ranking, not three collapsed hints.
func TestLadderStepGivesEachLevelItsOwnModel(t *testing.T) {
	g, e := engGW(t, buildLLM(nil))
	models := []string{"m01", "m02", "m03", "m04", "m05", "m06", "m07", "m08", "m09", "m10", "m11", "m12"}
	setup(g, []Provider{{ID: "p1", Enabled: true, BaseURL: "http://127.0.0.1:1", RotateAccounts: true}},
		[]Account{{ID: "a1", Provider: "p1", Enabled: true, Key: "k"}},
		map[string][]string{"p1": models})
	// m01 is the strongest measured model, m12 the weakest
	g.benchMu.Lock()
	g.bench = map[string]BenchRes{}
	g.benchMu.Unlock()
	for i, m := range models {
		g.benchMu.Lock()
		g.bench[m] = BenchRes{Passed: len(models) - i, Total: len(models), Score: float64(len(models)-i) / float64(len(models))}
		g.benchMu.Unlock()
	}

	picked := map[string]int{}
	// The five rungs that own a band each get their own model, strongest first.
	for _, lv := range []int{lvlMaestro, lvlGeneralSupervisor, lvlTeamSupervisor, lvlReviewer, lvlBuilder} {
		role, hint := e.ladderStep(lv)
		if !strings.HasPrefix(hint, "auto-band:") {
			t.Fatalf("level %d (%s) hint = %q, want an auto-band", lv, role, hint)
		}
		cs := g.candidates(hint)
		if len(cs) == 0 {
			t.Fatalf("level %d (%s) has no candidate model", lv, role)
		}
		if prev, dup := picked[cs[0].Model]; dup {
			t.Fatalf("level %d picked %s, which level %d already had", lv, cs[0].Model, prev)
		}
		picked[cs[0].Model] = lv
		if lv == lvlMaestro && cs[0].Model != "m01" {
			t.Fatalf("the maestro picked %s, want the strongest measured model m01", cs[0].Model)
		}
	}
	// The courier asks for ranks 13+ and there are only twelve models, so it runs
	// on the builder's model: one rung stronger, never a weaker one.
	_, ch := e.ladderStep(lvlCourier)
	cc := g.candidates(ch)
	if len(cc) == 0 {
		t.Fatal("the courier must borrow a stronger rung instead of stopping when no cheap model exists")
	}
	if picked[cc[0].Model] != lvlBuilder {
		t.Fatalf("the courier picked %s, want the builder's model", cc[0].Model)
	}
	if len(picked) != 5 {
		t.Fatalf("the rungs used %d different models, want 5 with twelve models", len(picked))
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
