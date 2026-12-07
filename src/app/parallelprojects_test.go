package app

// Tests for stream 5 item 24 (parallel projects). Every run here is a real
// engine run: real ledger, real gates (go build / go test inside the project),
// a fake model that answers with real compiling Go code. The only fake part is
// the model itself, which is the same fake the engine tests use.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// s5Project writes a project the engine can really start: SPEC.md, its approval
// hash, and a real plan in the memory ledger.
func s5Project(t *testing.T, g *Gateway, name string, items int) {
	t.Helper()
	dir := filepath.Join(g.P.Root, "projects", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	spec := []byte("# مواصفات\nدالة Add بتجمع رقمين، ومعاها اختبار.")
	if err := os.WriteFile(filepath.Join(dir, "SPEC.md"), spec, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".spec-approved"), []byte(specHash(spec)), 0o644); err != nil {
		t.Fatal(err)
	}
	md := "# المرحلة 1\n"
	for i := 1; i <= items; i++ {
		md += strconv.Itoa(i) + ". دالة Add في calc.go مع اختبار يقبل Add(2,3)=5\n"
	}
	if _, _, _, err := g.Mem.ImportPlan(name, md); err != nil {
		t.Fatal(err)
	}
}

// s5LLM is a model that reports which project is building and waits for a
// release, so a test can see exactly how many projects run at the same time.
type s5LLM struct {
	started chan string
	release chan struct{}
	mu      sync.Mutex
	calls   map[string]int
}

func newS5LLM() *s5LLM {
	return &s5LLM{started: make(chan string, 32), release: make(chan struct{}), calls: map[string]int{}}
}

func (l *s5LLM) fn(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
	l.mu.Lock()
	l.calls[project]++
	l.mu.Unlock()
	if strings.Contains(msgs[0].Content, "مراجع مستقل") {
		select {
		case <-l.release:
		case <-ctx.Done():
			return "", "", ctx.Err()
		}
		return "VERDICT: PASS", "m", nil
	}
	select {
	case l.started <- project:
	default:
	}
	select {
	case <-l.release:
	case <-ctx.Done():
		return "", "", ctx.Err()
	}
	return goodCode, "m", nil
}

func (l *s5LLM) callsFor(project string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.calls[project]
}

func s5ParallelGW(t *testing.T) (*Gateway, *httptest.Server, *Engine, *s5LLM) {
	t.Helper()
	l := newS5LLM()
	g, e := engGW(t, l.fn)
	mux := http.NewServeMux()
	g.registerStream5(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(func() {
		e.StopAll()
		g.shutdownParallel(g.parallelSched())
		parallelReg.Lock()
		delete(parallelReg.m, g)
		parallelReg.Unlock()
		srv.Close()
	})
	return g, srv, e, l
}

// s5waitStatus waits longer than the engine helper (three projects run gates
// at the same time here, so the wall clock is bigger).
func s5waitStatus(t *testing.T, e *Engine, p string, want ...string) RunState {
	t.Helper()
	for i := 0; i < 1200; i++ {
		s := e.State(p)
		for _, w := range want {
			if s.Status == w {
				return s
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("project %s never reached %v, last %+v", p, want, e.State(p))
	return RunState{}
}

func s5row(out map[string]any, project string) map[string]any {
	for _, it := range out["projects"].([]any) {
		row := it.(map[string]any)
		if row["project"] == project {
			return row
		}
	}
	return nil
}

// the cap is real: with limit 2 and three ready projects, exactly two run and
// the third waits in the queue until a slot frees.
func TestParallelStartRunsAtMostLimit(t *testing.T) {
	g, srv, e, l := s5ParallelGW(t)
	for _, p := range []string{"p1", "p2", "p3"} {
		s5Project(t, g, p, 1)
	}
	code, out := xpost(t, srv, "/api/parallel/start", `{"projects":["p1","p2","p3"],"limit":2}`)
	if code != 200 {
		t.Fatalf("parallel start: %d %v", code, out)
	}
	if out["limit"].(float64) != 2 {
		t.Fatalf("limit not applied: %v", out["limit"])
	}
	started := map[string]bool{}
	for i := 0; i < 2; i++ {
		select {
		case p := <-l.started:
			if started[p] {
				t.Fatalf("the same project started twice: %s", p)
			}
			started[p] = true
		case <-time.After(20 * time.Second):
			t.Fatalf("only %d projects started", i)
		}
	}
	// the third one is queued, not running
	var queued string
	for _, p := range []string{"p1", "p2", "p3"} {
		if !started[p] {
			queued = p
		}
	}
	if queued == "" {
		t.Fatal("no project was left for the queue")
	}
	_, st := xget(t, srv, "/api/parallel/status")
	if st["active"].(float64) != 2 || len(st["queue"].([]any)) != 1 {
		t.Fatalf("status while full: %v", st)
	}
	if st["queue"].([]any)[0] != queued {
		t.Fatalf("queue %v, want %s", st["queue"], queued)
	}
	if row := s5row(st, queued); row == nil || row["queued"] != true {
		t.Fatalf("queued project not marked in the rows: %v", st["projects"])
	}
	// nothing else may start while both slots are busy
	select {
	case p := <-l.started:
		t.Fatalf("a third project started while the limit of 2 was full: %s", p)
	case <-time.After(500 * time.Millisecond):
	}

	close(l.release)
	s5waitStatus(t, e, queued, "done", "blocked")
	for p := range started {
		s5waitStatus(t, e, p, "done", "blocked")
	}
	for _, p := range []string{"p1", "p2", "p3"} {
		if s := e.State(p).Status; s != "done" {
			t.Fatalf("%s ended %s, want done", p, s)
		}
		if accepted, total, _ := g.Mem.Progress(p); accepted != 1 || total != 1 {
			t.Fatalf("%s ledger: %d/%d", p, accepted, total)
		}
	}
	_, st = xget(t, srv, "/api/parallel/status")
	if len(st["queue"].([]any)) != 0 || st["active"].(float64) != 0 {
		t.Fatalf("scheduler not idle after finishing: %v", st)
	}
}

// a project that cannot start is reported with the real reason, and the rest
// still run.
func TestParallelStartReportsWhyAProjectCannotRun(t *testing.T) {
	g, srv, e, l := s5ParallelGW(t)
	close(l.release)
	s5Project(t, g, "ok1", 1)
	if err := os.MkdirAll(filepath.Join(g.P.Root, "projects", "nospec"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, out := xpost(t, srv, "/api/parallel/start", `{"projects":["ok1","nospec"]}`)
	if code != 200 {
		t.Fatalf("start: %d %v", code, out)
	}
	row := s5row(out, "nospec")
	if row == nil {
		t.Fatalf("nospec missing from the rows: %v", out["projects"])
	}
	if !strings.Contains(row["reason"].(string), "مفيش مواصفات") {
		t.Fatalf("reason not reported: %v", row["reason"])
	}
	s5waitStatus(t, e, "ok1", "done", "blocked")
	if s := e.State("ok1").Status; s != "done" {
		t.Fatalf("ok1 ended %s", s)
	}
	if s := e.State("nospec").Status; s != "idle" {
		t.Fatalf("nospec must never start, state %s", s)
	}
	// an unready list with nothing ready at all is a clear refusal
	_, out = xpost(t, srv, "/api/parallel/start", `{"projects":["nospec"]}`)
	if row := s5row(out, "nospec"); row == nil || !strings.Contains(row["reason"].(string), "مفيش مواصفات") {
		t.Fatalf("refusal lost its reason: %v", out)
	}
}

// stopping one project clears it from the queue; stopping all leaves nothing
// running and nothing queued.
func TestParallelStopClearsWork(t *testing.T) {
	g, srv, e, _ := s5ParallelGW(t)
	for _, p := range []string{"s1", "s2", "s3"} {
		s5Project(t, g, p, 1)
	}
	code, out := xpost(t, srv, "/api/parallel/start", `{"projects":["s1","s2","s3"],"limit":1}`)
	if code != 200 {
		t.Fatalf("start: %d %v", code, out)
	}
	if out["active"].(float64) != 1 || len(out["queue"].([]any)) != 2 {
		t.Fatalf("expected one running and two queued: %v", out)
	}
	running := out["queue"].([]any)
	_ = running
	// stop the running one by name
	var busy string
	for _, p := range []string{"s1", "s2", "s3"} {
		if st := e.State(p).Status; st == "running" || st == "waiting" {
			busy = p
		}
	}
	if busy == "" {
		t.Fatal("no project is running")
	}
	code, out = xpost(t, srv, "/api/parallel/stop", `{"project":"`+busy+`"}`)
	if code != 200 {
		t.Fatalf("stop one: %d %v", code, out)
	}
	s5waitStatus(t, e, busy, "stopped")
	code, out = xpost(t, srv, "/api/parallel/stop", `{"all":true}`)
	if code != 200 {
		t.Fatalf("stop all: %d %v", code, out)
	}
	if len(out["queue"].([]any)) != 0 || out["active"].(float64) != 0 {
		t.Fatalf("queue or active left after stop all: %v", out)
	}
	for _, p := range []string{"s1", "s2", "s3"} {
		s5waitStatus(t, e, p, "stopped", "idle")
	}
	// bad name refused
	if code, _ := xpost(t, srv, "/api/parallel/stop", `{"project":"bad/name"}`); code != 400 {
		t.Fatalf("bad project name accepted: %d", code)
	}
}

func TestParallelLimitPersistsAndValidates(t *testing.T) {
	g, srv, _, _ := s5ParallelGW(t)
	code, out := xpost(t, srv, "/api/parallel/limit", `{"limit":3}`)
	if code != 200 || out["limit"].(float64) != 3 {
		t.Fatalf("set limit: %d %v", code, out)
	}
	g2, err := newTestGateway(t, g.P.Root)
	if err != nil {
		t.Fatal(err)
	}
	if got := g2.loadParallelLimit(); got != 3 {
		t.Fatalf("limit not saved, reloaded %d", got)
	}
	for _, bad := range []string{`{"limit":0}`, `{"limit":9}`} {
		if code, _ := xpost(t, srv, "/api/parallel/limit", bad); code != 400 {
			t.Fatalf("limit %s accepted", bad)
		}
	}
	if code, _ := xget(t, srv, "/api/parallel/limit"); code != 405 {
		t.Fatalf("GET on limit accepted: %d", code)
	}
}

// with no project list, the scheduler takes everything ready in priority order,
// which is how items 24 and 25 work together.
func TestParallelStartUsesPriorityOrder(t *testing.T) {
	g, srv, e, l := s5ParallelGW(t)
	s5Project(t, g, "low", 1)
	s5Project(t, g, "high", 1)
	if err := g.prioSet("high", 1, "الأهم"); err != nil {
		t.Fatal(err)
	}
	if err := g.prioSet("low", 3, ""); err != nil {
		t.Fatal(err)
	}
	code, out := xpost(t, srv, "/api/parallel/start", `{"limit":1}`)
	if code != 200 {
		t.Fatalf("start by priority: %d %v", code, out)
	}
	if out["by_priority"] != true {
		t.Fatalf("start did not report priority ordering: %v", out["by_priority"])
	}
	select {
	case first := <-l.started:
		if first != "high" {
			t.Fatalf("started %s first, priority said high", first)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("nothing started")
	}
	if q := out["queue"].([]any); len(q) != 1 || q[0] != "low" {
		t.Fatalf("queue %v, want [low]", out["queue"])
	}
	close(l.release)
	s5waitStatus(t, e, "low", "done", "blocked")
	s5waitStatus(t, e, "high", "done", "blocked")
	if e.State("low").Status != "done" || e.State("high").Status != "done" {
		t.Fatalf("both should finish: low %s high %s", e.State("low").Status, e.State("high").Status)
	}
	if l.callsFor("high") == 0 || l.callsFor("low") == 0 {
		t.Fatal("a project never reached the model")
	}
}
