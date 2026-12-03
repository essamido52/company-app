package app

import (
	"strings"
	"testing"
)

// These tests pin the structure the design decisions file agreed on: maestro at
// the top, a general supervisor under it, one supervisor per team, builder and
// reviewer teams, and cheap courier models, with an error fixed at the lowest
// level that can fix it and escalated one rung at a time.

func TestLadderHasTheAgreedStructure(t *testing.T) {
	l := defaultLadder()
	want := []string{"courier", "builder", "reviewer", "team-supervisor", "general-supervisor", "maestro"}
	if len(l.Roles) != len(want) {
		t.Fatalf("ladder has %d rungs, want %d", len(l.Roles), len(want))
	}
	for i, key := range want {
		if l.Roles[i].Key != key {
			t.Fatalf("rung %d = %q, want %q", i, l.Roles[i].Key, key)
		}
		if l.Roles[i].Arabic == "" || l.Roles[i].Duty == "" {
			t.Fatalf("rung %q has no Arabic name or duty", key)
		}
	}
	// strength must fall as the ladder climbs: maestro strongest, courier weakest
	for i := 1; i < len(l.Roles); i++ {
		if l.Roles[i].Tier >= l.Roles[i-1].Tier {
			t.Fatalf("rung %q (tier %d) is not stronger than %q (tier %d)",
				l.Roles[i].Key, l.Roles[i].Tier, l.Roles[i-1].Key, l.Roles[i-1].Tier)
		}
	}
}

func TestLadderFixesAtLowestCapableLevel(t *testing.T) {
	cases := []struct {
		failures []string
		repeats  int
		want     int
	}{
		{[]string{"gofmt: file is not formatted"}, 0, lvlBuilder},
		{[]string{"build failed: undefined: foo"}, 0, lvlBuilder},
		{[]string{"test TestTotal failed"}, 0, lvlReviewer},
		{[]string{"lint: unused variable"}, 0, lvlReviewer},
		{[]string{"المواصفات ناقصة"}, 0, lvlTeamSupervisor},
		{[]string{"test failed"}, 2, lvlGeneralSupervisor},
		{[]string{"conflict with decision 12"}, 0, lvlMaestro},
	}
	for _, c := range cases {
		kind := ladderKindOf(c.failures, c.repeats)
		got := ladderStartLevel(kind)
		if got != c.want {
			t.Fatalf("%v (repeats %d): kind %s starts at %d, want %d", c.failures, c.repeats, kind, got, c.want)
		}
	}
}

func TestLadderEscalatesOneRungAtATime(t *testing.T) {
	level := lvlBuilder
	for i := 0; i < 10; i++ {
		next := ladderNextLevel(level, errBuild, false)
		if next > level+1 {
			t.Fatalf("escalated from %d to %d, more than one rung", level, next)
		}
		level = next
	}
	if level != lvlMaestro {
		t.Fatalf("the ladder stopped at %d, want the maestro", level)
	}
	if fixed := ladderNextLevel(lvlReviewer, errTest, true); fixed != lvlReviewer {
		t.Fatalf("a fixed step moved to %d, want to stay", fixed)
	}
}

func TestLadderPicksModelByMeasuredStrength(t *testing.T) {
	ranked := []string{"strong-model", "mid-model", "cheap-model"}
	tiers := map[string]int{"strong-model": 1, "mid-model": 5, "cheap-model": 9}
	l := defaultLadder()

	role, model, ok := l.ladderPlan(lvlBuilder, errBuild, ranked, tiers)
	if !ok || role.Key != "builder" {
		t.Fatalf("builder plan failed: %+v %v", role, ok)
	}
	if model != "mid-model" {
		t.Fatalf("builder picked %q, want the strongest model within tier 6 (mid-model)", model)
	}
	role, model, ok = l.ladderPlan(lvlCourier, errBuild, ranked, tiers)
	if !ok || model != "cheap-model" {
		t.Fatalf("courier picked %q, want cheap-model", model)
	}
	role, model, ok = l.ladderPlan(lvlMaestro, errConflict, ranked, tiers)
	if !ok || model != "strong-model" {
		t.Fatalf("maestro picked %q, want strong-model", model)
	}
	// no model strong enough for the rung: say so instead of downgrading silently
	if _, _, ok := l.ladderPlan(lvlMaestro, errConflict, []string{"cheap-model"}, tiers); ok {
		t.Fatal("the maestro accepted a weak-only list; it must report that nothing fits")
	}
}

func TestLadderRulesCarryGeneralAndProjectRules(t *testing.T) {
	got := ladderRules("ماتكتبش توكن في الكود", "المشروع ده بايثون")
	if !strings.Contains(got, "قواعد عامة") || !strings.Contains(got, "قواعد المشروع") {
		t.Fatalf("rules missing a section: %q", got)
	}
	if strings.Contains(ladderRules("", ""), "قواعد") {
		t.Fatalf("rules invented a section when there were no rules: %q", ladderRules("", ""))
	}
	if only := ladderRules("قاعدة", ""); strings.Contains(only, "قواعد المشروع") {
		t.Fatalf("a project section appeared with no project rules: %q", only)
	}
}
