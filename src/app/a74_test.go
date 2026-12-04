package app

// A18 group 4 (items 8-13): real time per phase, project health verdict,
// usage dashboard over time, context inspector, money value, compare two
// projects. UI wiring is verified by page-content greps (uiWant).

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPlanTimingFromRealEvents(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(g.projectPath("p1"), 0o755)
	ins := func(num int, phase, text string) {
		if _, err := g.Mem.DB.Exec(`INSERT INTO plan_items(project,num,phase,step,text,text_hash,status,updated) VALUES(?,?,?,?,?,?,?,?)`,
			"p1", num, phase, "", text, sha([]byte(text)), "pending", now()); err != nil {
			t.Fatal(err)
		}
	}
	ins(1, "مرحلة 1", "أول نقطة")
	ins(2, "مرحلة 2", "تاني نقطة")
	t0 := time.Now().Add(-2 * time.Hour)
	t1 := time.Now().Add(-1 * time.Hour)
	ev := func(num int, ts time.Time) {
		if _, err := g.Mem.DB.Exec(`INSERT INTO events(project,ts,kind,role,model,item,text) VALUES(?,?,?,?,?,?,?)`,
			"p1", ts.Format(time.RFC3339), "run", "company", "m", num, "x"); err != nil {
			t.Fatal(err)
		}
	}
	ev(1, t0)
	ev(1, t1)
	code, out := a63Call(t, g, (*Gateway).registerPlanTiming, "GET", "/api/plan/timing?project=p1", "")
	if code != 200 {
		t.Fatalf("timing must succeed: %d %v", code, out)
	}
	phs, ok := out["phases"].([]any)
	if !ok || len(phs) != 2 {
		t.Fatalf("two phases: %v", out)
	}
	var p1, p2 map[string]any
	for _, x := range phs {
		m := x.(map[string]any)
		if m["phase"] == "مرحلة 1" {
			p1 = m
		} else {
			p2 = m
		}
	}
	if p1 == nil || p1["minutes"].(float64) < 59 {
		t.Fatalf("phase 1 must carry about an hour of real time: %v", phs)
	}
	if p2 == nil || p2["minutes"].(float64) != 0 {
		t.Fatalf("a phase with no events has no time: %v", p2)
	}
}

func TestProjectHealthVerdict(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(g.projectPath("p1"), 0o755)
	get := func() map[string]any {
		code, out := a63Call(t, g, (*Gateway).registerProjectHealth, "GET", "/api/project/health?project=p1", "")
		if code != 200 {
			t.Fatalf("health must succeed: %d %v", code, out)
		}
		h, _ := out["health"].(map[string]any)
		return h
	}
	if h := get(); h["verdict"] != "محتاج مواصفات" {
		t.Fatalf("no spec means the spec verdict: %v", h)
	}
	spec := []byte("# مواصفات\nنص\n")
	os.WriteFile(filepath.Join(g.projectPath("p1"), "SPEC.md"), spec, 0o644)
	if h := get(); h["verdict"] != "مستني موافقتك" {
		t.Fatalf("an unapproved spec waits for approval: %v", h)
	}
	os.WriteFile(filepath.Join(g.projectPath("p1"), ".spec-approved"), []byte(specHash(spec)), 0o644)
	if h := get(); h["verdict"] != "محتاج خطة" {
		t.Fatalf("an approved spec without a plan needs a plan: %v", h)
	}
	if _, err := g.Mem.DB.Exec(`INSERT INTO plan_items(project,num,phase,step,text,text_hash,status,updated) VALUES(?,?,?,?,?,?,?,?)`,
		"p1", 1, "م", "", "اعمل كده", sha([]byte("اعمل كده")), "accepted", now()); err != nil {
		t.Fatal(err)
	}
	if h := get(); h["verdict"] != "ماشتغلش لسه" {
		t.Fatalf("a plan without events has not run yet: %v", h)
	}
	if _, err := g.Mem.DB.Exec(`INSERT INTO events(project,ts,kind,role,model,item,text) VALUES(?,?,?,?,?,?,?)`,
		"p1", now(), "run", "company", "m", 1, "x"); err != nil {
		t.Fatal(err)
	}
	if h := get(); h["verdict"] != "مكتمل" {
		t.Fatalf("every item accepted means done: %v", h)
	}
	// all projects at once
	code, out := a63Call(t, g, (*Gateway).registerProjectHealth, "GET", "/api/project/health", "")
	if code != 200 {
		t.Fatal(code)
	}
	if ps, ok := out["projects"].([]any); !ok || len(ps) != 1 {
		t.Fatalf("the no-arg form lists every project: %v", out)
	}
}

func TestA74ToA79UIWiring(t *testing.T) {
	s := uiIndex(t)
	uiWant(t, s,
		// A74 real time per phase
		"الوقت الحقيقي لكل مرحلة", "ptmShow()", "/api/plan/timing",
		// A75 health verdict per project
		"صحة المشروع", "phlShow()", "/api/project/health",
		// A76 usage dashboard over time
		"الاستخدام عبر الوقت", "usageShow()", "/api/usage/history",
		// A77 context inspector
		"مفتش السياق", "ctxShow()", "/api/requests",
		// A78 money value
		"القيمة بالفلوس", "costShow()", "/api/d/cost-estimate",
		// A79 compare two projects
		"قارن مشروعين", "cmpRun()", "/api/runs/compare",
	)
}

func TestCostEstimateEndpointAnswersWithItsAssumptions(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	code, out := a63Call(t, g, func(g *Gateway, mux *http.ServeMux) { g.registerCostEstimate(mux) }, "GET", "/api/d/cost-estimate?days=7", "")
	if code != 200 {
		t.Fatalf("the estimate endpoint must answer: %d %v", code, out)
	}
	// no logs yet: an explicit hint, never invented numbers
	if out["hint"] == nil {
		t.Fatalf("with no logs the answer says so: %v", out)
	}
}
