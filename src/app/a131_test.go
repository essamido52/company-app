package app

// 131: a real completion percentage, counted from the plan items themselves. A project
// with no plan has no percentage at all (it is not "100% done"), and the number moves
// when an item is accepted.

import (
	"os"
	"testing"
)

func TestPlanProgressIsCountedFromThePlanItems(t *testing.T) {
	g := testGW(t)
	g.Mem = openTestStore(t, g.P.Root)
	d := sdNewProject(t, g, "pg")
	sdWriteFile(t, d, "a.go", "package a\n")
	mux := sdMux(g)

	code, out := sdDo(t, mux, "GET", "/api/d/project-stats?project=pg", nil)
	if code != 200 {
		t.Fatalf("stats: %d %v", code, out)
	}
	if _, has := out["plan"]; has {
		t.Fatalf("131: a project with no plan must not show a percentage: %v", out["plan"])
	}

	os.MkdirAll(g.projectPath("pg"), 0o755)
	ins := func(num int, status string) {
		if _, err := g.Mem.DB.Exec(`INSERT INTO plan_items(project,num,phase,step,text,text_hash,status,updated) VALUES(?,?,?,?,?,?,?,?)`,
			"pg", num, "م", "", "خطوة "+itoa(num), sha([]byte("خطوة "+itoa(num))), status, now()); err != nil {
			t.Fatal(err)
		}
	}
	ins(1, "accepted")
	ins(2, "pending")
	ins(3, "pending")
	ins(4, "failed")

	_, out = sdDo(t, mux, "GET", "/api/d/project-stats?project=pg", nil)
	plan, ok := out["plan"].(map[string]any)
	if !ok {
		t.Fatalf("131: the stats must carry the plan progress: %v", out)
	}
	if plan["accepted"] != float64(1) || plan["total"] != float64(4) || plan["percent"] != float64(25) {
		t.Fatalf("131: 1 of 4 accepted is 25%%, got %v", plan)
	}

	// accepting another item moves the number, and a failed item is not progress
	if err := g.Mem.Accept("pg", 2, []string{"build", "vet", "test"}, 1); err != nil {
		t.Fatal(err)
	}
	_, out = sdDo(t, mux, "GET", "/api/d/project-stats?project=pg", nil)
	plan = out["plan"].(map[string]any)
	if plan["accepted"] != float64(2) || plan["percent"] != float64(50) {
		t.Fatalf("131: 2 of 4 accepted is 50%%, got %v", plan)
	}
}
