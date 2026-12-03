package app

// Tests for stream 5 item 25 (project priorities). Real project folders, real
// ledger progress, and the saved file is read back by a fresh gateway so
// persistence is proven, not assumed.

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func s5PrioGW(t *testing.T) (*Gateway, *httptest.Server) {
	t.Helper()
	l := newS5LLM()
	close(l.release)
	g, _ := engGW(t, l.fn)
	mux := http.NewServeMux()
	g.registerStream5(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return g, srv
}

func s5prioRow(t *testing.T, out map[string]any, project string) map[string]any {
	t.Helper()
	for _, it := range out["items"].([]any) {
		row := it.(map[string]any)
		if row["project"] == project {
			return row
		}
	}
	t.Fatalf("project %s missing from the priority list: %v", project, out["items"])
	return nil
}

// the list shows the priority next to real progress, and the run order follows
// it: highest priority first, then the project closest to finishing.
func TestPriorityListOrdersReadyProjects(t *testing.T) {
	g, srv := s5PrioGW(t)
	s5Project(t, g, "alpha", 2)
	s5Project(t, g, "beta", 1)
	s5Project(t, g, "gamma", 1)
	if err := os.MkdirAll(filepath.Join(g.P.Root, "projects", "draft"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, set := range []string{
		`{"project":"gamma","priority":1,"note":"أهم حاجة"}`,
		`{"project":"alpha","priority":2}`,
	} {
		if code, out := xpost(t, srv, "/api/priority/set", set); code != 200 {
			t.Fatalf("set priority: %d %v", code, out)
		}
	}
	code, out := xget(t, srv, "/api/priority/list")
	if code != 200 {
		t.Fatalf("list: %d", code)
	}
	order := out["order"].([]any)
	want := []string{"gamma", "alpha", "beta"}
	if len(order) != len(want) {
		t.Fatalf("ready order %v, want %v", order, want)
	}
	for i, w := range want {
		if order[i] != w {
			t.Fatalf("ready order %v, want %v", order, want)
		}
	}
	if row := s5prioRow(t, out, "gamma"); row["priority"].(float64) != 1 || row["note"] != "أهم حاجة" {
		t.Fatalf("gamma row wrong: %v", row)
	}
	if row := s5prioRow(t, out, "alpha"); row["priority"].(float64) != 2 || row["pending"].(float64) != 2 {
		t.Fatalf("alpha row wrong: %v", row)
	}
	if row := s5prioRow(t, out, "beta"); row["priority"].(float64) != 0 || row["ready"] != true {
		t.Fatalf("beta should have no priority but be ready: %v", row)
	}
	// a project with no spec is listed with its real reason and stays out of the order
	draft := s5prioRow(t, out, "draft")
	if draft["ready"] != false {
		t.Fatalf("draft must not be ready: %v", draft)
	}
	if !strings.Contains(draft["reason"].(string), "مفيش مواصفات") {
		t.Fatalf("draft reason: %v", draft["reason"])
	}
	if out["set"].(float64) != 2 || out["count"].(float64) != 4 {
		t.Fatalf("counters wrong: set %v count %v", out["set"], out["count"])
	}
}

func TestPrioritySetValidation(t *testing.T) {
	g, srv := s5PrioGW(t)
	s5Project(t, g, "alpha", 1)
	for _, bad := range []string{
		`{"project":"alpha","priority":0}`,
		`{"project":"alpha","priority":4}`,
		`{"project":"nope","priority":1}`,
		`{"project":"bad name","priority":1}`,
	} {
		if code, out := xpost(t, srv, "/api/priority/set", bad); code != 400 {
			t.Fatalf("%s accepted: %d %v", bad, code, out)
		}
	}
	if code, _ := xget(t, srv, "/api/priority/set"); code != 405 {
		t.Fatalf("GET on set accepted: %d", code)
	}
	if g.priorityOf("alpha") != 0 {
		t.Fatal("a refused request changed the stored priority")
	}
}

// the priority is on disk, so a restarted program keeps it.
func TestPriorityPersistsAcrossReload(t *testing.T) {
	g, srv := s5PrioGW(t)
	s5Project(t, g, "alpha", 1)
	if code, out := xpost(t, srv, "/api/priority/set", `{"project":"alpha","priority":2}`); code != 200 {
		t.Fatalf("set: %d %v", code, out)
	}
	g2, err := newTestGateway(t, g.P.Root)
	if err != nil {
		t.Fatal(err)
	}
	if got := g2.priorityOf("alpha"); got != 2 {
		t.Fatalf("reloaded priority %d, want 2", got)
	}
	if _, err := os.Stat(filepath.Join(g.P.Data(), "priorities.json")); err != nil {
		t.Fatalf("priorities file missing: %v", err)
	}
}

func TestPriorityClearOneAndAll(t *testing.T) {
	g, srv := s5PrioGW(t)
	s5Project(t, g, "alpha", 1)
	s5Project(t, g, "beta", 1)
	xpost(t, srv, "/api/priority/set", `{"project":"alpha","priority":1}`)
	xpost(t, srv, "/api/priority/set", `{"project":"beta","priority":2}`)
	code, out := xpost(t, srv, "/api/priority/clear", `{"project":"alpha"}`)
	if code != 200 {
		t.Fatalf("clear one: %d %v", code, out)
	}
	if g.priorityOf("alpha") != 0 || g.priorityOf("beta") != 2 {
		t.Fatalf("clear one wrong: alpha %d beta %d", g.priorityOf("alpha"), g.priorityOf("beta"))
	}
	code, out = xpost(t, srv, "/api/priority/clear", `{"all":true}`)
	if code != 200 {
		t.Fatalf("clear all: %d %v", code, out)
	}
	if g.priorityOf("beta") != 0 {
		t.Fatal("clear all left a priority behind")
	}
	_, list := xget(t, srv, "/api/priority/list")
	if list["set"].(float64) != 0 {
		t.Fatalf("list still reports set priorities: %v", list["set"])
	}
	if code, _ := xpost(t, srv, "/api/priority/clear", `{"project":"bad name"}`); code != 400 {
		t.Fatalf("bad project name accepted: %d", code)
	}
}
