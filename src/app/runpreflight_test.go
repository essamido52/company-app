// A first run must not stop on one bare line. These tests hold the preflight: the whole
// chain (key, spec, approval, plan, writable folder) in order, each with the page that
// fixes it, and the start button returning all of it at once.

package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pfProject makes an empty project folder and returns its name.
func pfProject(t *testing.T, g *Gateway, name string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(g.P.Root, "projects", name), 0o755); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestThePreflightListsTheWholeChainInOrder(t *testing.T) {
	g := testGW(t)
	p := pfProject(t, g, "pf1")
	steps, ready := g.runPreflight(p)
	if ready {
		t.Fatal("an empty project cannot be ready to run")
	}
	want := []string{"key", "spec", "approve", "plan", "tool", "folder"}
	if len(steps) != len(want) {
		t.Fatalf("the chain has %d steps, want %d: %+v", len(steps), len(want), steps)
	}
	for i, k := range want {
		if k == "tool" {
			continue // the tool step is about the machine, not about the project being empty
		}
		if steps[i].Key != k {
			t.Fatalf("step %d is %q, want %q (the order is the order you have to do them)", i, steps[i].Key, k)
		}
		if steps[i].OK && k != "folder" {
			t.Fatalf("step %q cannot be done on an empty project", k)
		}
		if steps[i].Fix == "" || steps[i].Page == "" || steps[i].Why == "" {
			t.Fatalf("every missing step needs what/why/fix/page: %+v", steps[i])
		}
	}
	// the folder step is the only one an empty project passes
	if !steps[4].OK {
		t.Fatalf("a fresh folder must be writable: %+v", steps[4])
	}
	sum := preflightSummary(steps)
	if !strings.Contains(sum, "اللي ناقص بالترتيب") {
		t.Fatalf("the summary must list what is missing in order: %q", sum)
	}
	if !strings.Contains(sum, "الحسابات والمزودين") {
		t.Fatalf("the summary must name the page that fixes the key step: %q", sum)
	}
	if !strings.Contains(sum, "الخطة") {
		t.Fatalf("the summary must name the plan page: %q", sum)
	}
}

func TestThePreflightTurnsGreenStepByStep(t *testing.T) {
	g := testGW(t)
	p := pfProject(t, g, "pf2")
	dir := filepath.Join(g.P.Root, "projects", p)
	spec := []byte("# spec\n- [ ] 1. اعمل حاجة\n")
	if err := os.WriteFile(filepath.Join(dir, "SPEC.md"), spec, 0o644); err != nil {
		t.Fatal(err)
	}
	steps, ready := g.runPreflight(p)
	if ready {
		t.Fatal("a spec alone is not enough to run")
	}
	if !stepOK(steps, "spec") {
		t.Fatal("the spec step must go green once SPEC.md exists")
	}
	if stepOK(steps, "approve") {
		t.Fatal("the approval step must stay red until the spec is approved")
	}
	// approve it the way the app does
	if err := os.WriteFile(filepath.Join(dir, ".spec-approved"), []byte(specHash(spec)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := g.Mem.ImportPlan(p, string(spec)); err != nil {
		t.Fatal(err)
	}
	steps, ready = g.runPreflight(p)
	if !stepOK(steps, "approve") {
		t.Fatal("the approval step must go green once the hash is written")
	}
	if !stepOK(steps, "plan") {
		t.Fatalf("the plan step must go green once the plan has an open item: %+v", steps)
	}
	// everything except the provider key
	for _, s := range steps {
		if s.Key == "key" {
			continue
		}
		if !s.OK {
			t.Fatalf("step %q should be done by now: %+v", s.Key, s)
		}
	}
	if stepOK(steps, "key") {
		t.Skip("ENV-SKIP: this gateway has a provider key configured, so the key step is green here")
	}
	sum := preflightSummary(steps)
	if !strings.Contains(sum, "مفتاح مزود") {
		t.Fatalf("with everything else done, the key must be the named blocker: %q", sum)
	}
}

func stepOK(steps []preflightStep, key string) bool {
	for _, s := range steps {
		if s.Key == key {
			return s.OK
		}
	}
	return false
}

// The route serves the chain as JSON for the run page.
func TestThePreflightRouteServesTheChain(t *testing.T) {
	g := testGW(t)
	p := pfProject(t, g, "pf3")
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, localReq("GET", "http://127.0.0.1/api/run/preflight?project="+p, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("the preflight route answered %d: %s", w.Code, w.Body.String())
	}
	var out struct {
		Ready   bool            `json:"ready"`
		Summary string          `json:"summary"`
		Steps   []preflightStep `json:"steps"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("the route must return JSON: %v (%s)", err, w.Body.String())
	}
	if out.Ready || len(out.Steps) != 6 || out.Summary == "" {
		t.Fatalf("unexpected preflight payload: %+v", out)
	}
}

// The start button used to return one bare line and leave the owner to find the rest.
// Now the first line stays the same and the whole chain follows it, in order.
func TestStartReturnsTheWholeChainNotOneBareLine(t *testing.T) {
	g, e := engGW(t, func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		return "ok", "m1", nil
	})
	p := pfProject(t, g, "pf5")
	err := e.Start(p)
	if err == nil {
		t.Fatal("a project with no spec must not start")
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "مفيش مواصفات للمشروع ده لسه") {
		t.Fatalf("the first line changed, the owner knows it: %q", msg)
	}
	if !strings.Contains(msg, "اللي ناقص بالترتيب") {
		t.Fatalf("the message must carry the rest of the chain, got %q", msg)
	}
	for _, want := range []string{"1) ملف المواصفات", "2) موافقتك على المواصفات", "3) خطة فيها نقاط"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("missing %q in %q", want, msg)
		}
	}
}
