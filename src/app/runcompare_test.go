package app

import (
	"strings"
	"testing"
)

func TestStreamCCompareRuns(t *testing.T) {
	a := scRunSummary{Label: "الأول", Accepted: 7, Total: 10, Events: 40, Failures: 2}
	b := scRunSummary{Label: "التاني", Accepted: 4, Total: 10, Events: 55, Failures: 6}
	d := scCompareRuns(a, b)
	if d.Better != "a" {
		t.Fatalf("better = %q", d.Better)
	}
	if d.AcceptedDelta != 3 || d.EventDelta != -15 || d.FailDelta != -4 {
		t.Fatalf("deltas = %+v", d)
	}
	if !strings.Contains(d.Summary, "الأول") {
		t.Fatalf("summary = %q", d.Summary)
	}
	same := scCompareRuns(a, a)
	if same.Better != "equal" {
		t.Fatalf("equal case = %+v", same)
	}
	tie := scCompareRuns(
		scRunSummary{Label: "x", Accepted: 5, Failures: 1},
		scRunSummary{Label: "y", Accepted: 5, Failures: 4},
	)
	if tie.Better != "a" {
		t.Fatalf("fewer failures should win: %+v", tie)
	}
}

func TestStreamCCompareHandler(t *testing.T) {
	g := testGW(t)
	code, out := scPost(t, g, "/api/runs/compare", map[string]any{"project_a": "one", "project_b": "two"})
	if code != 200 || out["ok"] != true {
		t.Fatalf("compare: %d %v", code, out)
	}
	diff, _ := out["diff"].(map[string]any)
	if diff == nil {
		t.Fatalf("no diff: %v", out)
	}
	code, _ = scPost(t, g, "/api/runs/compare", map[string]any{"project_a": "../x", "project_b": "two"})
	if code != 400 {
		t.Fatalf("bad project should be refused, code = %d", code)
	}
}
