package app

// The three features the features page lists as part of the run have to run
// inside the engine itself, not only behind their own endpoint. Each test here
// drives the real engine and watches the thing happen in the run.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

const planLine = "# المرحلة 1\n## خطوة 1\n1. دالة Add في calc.go مع اختبار: Add(2,3)=5\n"

func buildLLM(extra func(sys, user string) (string, bool)) LLM {
	return func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		sys := msgs[0].Content
		user := ""
		if len(msgs) > 1 {
			user = msgs[1].Content
		}
		switch {
		case strings.Contains(sys, "فريق استقبال"):
			return "فهمت.", "m1", nil
		case strings.Contains(sys, "مواصفات مكتوبة"):
			return "# مواصفات\nدالة Add تجمع رقمين.", "m1", nil
		case strings.Contains(sys, "خطة تنفيذ"):
			return planLine, "m1", nil
		case strings.Contains(sys, "مراجع مستقل"):
			return "VERDICT: PASS", "m2", nil
		}
		if extra != nil {
			if out, ok := extra(sys, user); ok {
				return out, "m1", nil
			}
		}
		return goodCode, "m1", nil
	}
}

func TestEnginePromptCarriesTeamRoles(t *testing.T) {
	var seen int32
	llm := buildLLM(func(sys, user string) (string, bool) {
		if strings.Contains(user, "فريق المشروع (من team.json)") &&
			strings.Contains(user, "مهندس الواجهة") && strings.Contains(user, "مراجع الكود") {
			atomic.AddInt32(&seen, 1)
		}
		return "", false
	})
	g, e := engGW(t, llm)
	setupProject(t, g, "calc")
	// the team is saved through the same endpoint the interface calls
	w := call(g, "/api/teamroles?project=calc", map[string]any{"roles": []map[string]any{
		{"name": "مهندس الواجهة", "duty": "يبني الواجهة", "tier": 2},
		{"name": "مراجع الكود", "duty": "يراجع الكود قبل التسليم", "tier": 3},
	}})
	if w.Code != 200 || !strings.Contains(strings.ReplaceAll(w.Body.String(), " ", ""), `"ok":true`) {
		t.Fatalf("saving the team: %d %s", w.Code, w.Body)
	}
	call(g, "/api/spec/approve", map[string]string{"project": "calc"})
	if w := call(g, "/api/plan/generate", map[string]string{"project": "calc"}); w.Code != 200 {
		t.Fatalf("plan %d %s", w.Code, w.Body)
	}
	if err := e.Start("calc"); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, "calc", "done", "blocked")
	if s := e.State("calc"); s.Status != "done" {
		t.Fatalf("run did not finish: %+v", s)
	}
	if seen == 0 {
		t.Fatal("the saved team never reached the builder prompt: team roles do not run in the engine")
	}
}

func TestEngineGateRunIncludesLintGate(t *testing.T) {
	g, e := engGW(t, nil)
	dir := g.projectDir("lintp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module lintp\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// unformatted Go: gofmt has to catch this
	bad := "package lintp\nfunc  Add( a,b int )int{return a+b}\n"
	if err := os.WriteFile(filepath.Join(dir, "bad.go"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	rs, err := e.Gates(dir) // exactly what workItem calls before accepting an item
	if err != nil {
		t.Fatal(err)
	}
	var lint *GateResult
	for i := range rs {
		if rs[i].ID == "lint" {
			lint = &rs[i]
		}
	}
	if lint == nil {
		t.Fatalf("the gate run the engine calls has no lint gate (%d gates)", len(rs))
	}
	if !lint.Applicable {
		t.Fatalf("the lint gate skipped itself: %+v", *lint)
	}
	if lint.Passed {
		t.Fatalf("gofmt must flag an unformatted file, the gate said pass: %+v", *lint)
	}
}

func TestEngineRunsSelfReviewAfterAccept(t *testing.T) {
	var calls int32
	var gotTarget, gotDir string
	g, e := engGW(t, buildLLM(nil))
	e.SelfReview = func(target, dir string) ([]selfProposal, int, error) {
		atomic.AddInt32(&calls, 1)
		gotTarget, gotDir = target, dir
		return []selfProposal{{ID: "t1", Title: "اقتراح تجريبي", Severity: "low"}}, 1, nil
	}
	setupProject(t, g, "calc")
	call(g, "/api/spec/approve", map[string]string{"project": "calc"})
	if w := call(g, "/api/plan/generate", map[string]string{"project": "calc"}); w.Code != 200 {
		t.Fatalf("plan %d %s", w.Code, w.Body)
	}
	if err := e.Start("calc"); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, "calc", "done", "blocked")
	if s := e.State("calc"); s.Status != "done" {
		evs, _ := e.Events("calc", 0, 100)
		for _, ev := range evs {
			t.Log(ev.Kind, ev.Role, ev.Text)
		}
		t.Fatalf("state %+v", s)
	}
	if calls == 0 {
		t.Fatal("self review never ran inside the engine after the item was accepted")
	}
	if gotTarget != "calc" || !strings.Contains(gotDir, "calc") {
		t.Fatalf("self review got target=%q dir=%q", gotTarget, gotDir)
	}
	evs, _ := e.Events("calc", 0, 300)
	found := false
	for _, ev := range evs {
		if ev.Role == "المراجعة الذاتية" && strings.Contains(ev.Text, "اقتراح تجريبي") {
			found = true
		}
	}
	if !found {
		t.Fatal("the self review result is not visible in the run feed")
	}
}
