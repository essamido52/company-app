package app

// Continuation: a run that was live when the process died continues by itself, a step
// that was interrupted leaves a checkpoint inside the step, and a real provider check
// records both sides of the request it made.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func checkpointStates(t *testing.T, g *Gateway, project string) map[string]int {
	t.Helper()
	rows, err := g.Mem.DB.Query(`SELECT COALESCE(state,'') FROM checkpoints WHERE project=?`, project)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var st string
		if err := rows.Scan(&st); err != nil {
			t.Fatal(err)
		}
		out[st]++
	}
	return out
}

// A run that was running when the process died continues without anyone pressing Start.
func TestRunResumesByItselfAfterRestart(t *testing.T) {
	g, e := engGW(t, buildLLM(nil))
	s5Project(t, g, "p9", 2)
	// the state a crash leaves behind: the run was live on item 1
	writeJSON(e.runsPath(), map[string]RunState{"p9": {Project: "p9", Status: "running", Item: 1, Text: "x", Updated: "11:00:00"}})
	got := e.ResumePending()
	if len(got) != 1 || got[0] != "p9" {
		t.Fatalf("a live run must be resumed by itself, got %v", got)
	}
	st := e.State("p9")
	switch st.Status {
	case "running", "waiting", "done", "blocked":
	default:
		t.Fatalf("the resumed run is %q, so it did not start", st.Status)
	}
	if _, ok := e.ResumedInfo("p9"); !ok {
		t.Fatal("the run must report that the boot continued it")
	}
	ev, _ := e.Events("p9", 0, 200)
	said := false
	for _, x := range ev {
		if strings.Contains(x.Text, "من غير ما تضغط Start") {
			said = true
		}
	}
	if !said {
		t.Fatal("the run must say in its events that it continued by itself")
	}
	e.StopAll()
}

// A run the owner stopped, or one waiting for a decision, is never restarted by itself.
func TestStoppedOrBlockedRunIsNotResumedByItself(t *testing.T) {
	g, e := engGW(t, buildLLM(nil))
	s5Project(t, g, "p9", 1)
	writeJSON(e.runsPath(), map[string]RunState{
		"p9": {Project: "p9", Status: "stopped", Updated: "11:00:00"},
		"p8": {Project: "p8", Status: "blocked", Updated: "11:00:00"},
		"p7": {Project: "p7", Status: "done", Updated: "11:00:00"},
	})
	if got := e.ResumePending(); len(got) != 0 {
		t.Fatalf("only a live run may be resumed, got %v", got)
	}
	if s := e.State("p9"); s.Status != "idle" {
		t.Fatalf("a stopped run came back as %q", s.Status)
	}
	if _, ok := e.ResumedInfo("p9"); ok {
		t.Fatal("nothing was resumed, so there is nothing to report")
	}
}

// The checkpoint is saved inside the step, not only at acceptance: a crash before the
// review keeps what the step already did.
func TestCheckpointIsSavedInsideTheStep(t *testing.T) {
	// a builder that writes real code and a reviewer that always refuses, so the step
	// runs to the end of its work without ever being accepted
	llm := func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		if strings.Contains(msgs[0].Content, "مراجع مستقل") {
			return "VERDICT: FAIL: مش كفاية", "m2", nil
		}
		return goodCode, "m1", nil
	}
	g, e := engGW(t, llm)
	s5Project(t, g, "p7", 1)
	e.Gates = func(dir string) ([]GateResult, error) {
		return []GateResult{{ID: "g1", Name: "فحص", Applicable: true, Passed: true}}, nil
	}
	e.MinPass = 1
	if err := e.Start("p7"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if checkpointStates(t, g, "p7")["draft"] > 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	states := checkpointStates(t, g, "p7")
	if states["started"] == 0 {
		t.Fatalf("no checkpoint when the attempt started: %v", states)
	}
	if states["draft"] == 0 {
		t.Fatalf("no checkpoint after the code was written and the checks passed: %v", states)
	}
	if states[""] > 0 {
		t.Fatalf("an acceptance checkpoint was written for an item the reviewer refused: %v", states)
	}
	e.StopAll()
}

// A real provider check sends one request on an explicit press and records both sides,
// with the key never written down.
func TestLivecheckRecordsRequestAndResponse(t *testing.T) {
	const key = "sk-test-secret-value"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":"bad key"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"تم"}}]}`))
	}))
	defer srv.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "custom", Name: "Custom", Enabled: true, BaseURL: srv.URL}},
		[]Account{{ID: "a1", Provider: "custom", Label: "حسابي", Key: key, Enabled: true}},
		map[string][]string{"custom": {"m-1"}})
	run, err := g.liveCheckOnce("custom", "")
	if err != nil {
		t.Fatalf("the real check failed: %v (%+v)", err, run)
	}
	if run.Status != 200 {
		t.Fatalf("status %d", run.Status)
	}
	if !strings.Contains(run.Request, "m-1") {
		t.Fatalf("the recorded request must carry the model: %s", run.Request)
	}
	if !strings.Contains(run.Response, "تم") {
		t.Fatalf("the recorded response must carry what came back: %s", run.Response)
	}
	if strings.Contains(run.Request, key) || strings.Contains(run.Auth, key) || strings.Contains(run.Response, key) {
		t.Fatal("the key must never be written into the record")
	}
	b, err := os.ReadFile(g.livecheckPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), key) {
		t.Fatal("the key leaked into the stored record file")
	}
	// a provider with no account is refused instead of sending anything
	if _, err := g.liveCheckOnce("nope", ""); err == nil {
		t.Fatal("a provider that does not exist must be refused")
	}
}

// Every model call the engine makes is recorded: what was sent and what came back.
func TestModelCallsAreRecorded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"رد الموديل"}}]}`))
	}))
	defer srv.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "custom", Name: "Custom", Enabled: true, BaseURL: srv.URL}},
		[]Account{{ID: "a1", Provider: "custom", Key: "k", Enabled: true}},
		map[string][]string{"custom": {"m-1"}})
	txt, _, err := g.chatLLM(context.Background(), "auto", "proj", []Msg{{"user", "اكتب حاجة"}})
	calls := g.recentCalls()
	if len(calls) != 1 {
		t.Fatalf("the call must be recorded once, got %d (%v, %v)", len(calls), txt, err)
	}
	c := calls[0]
	if c.Hint != "auto" || c.PromptChars == 0 || !strings.Contains(c.PromptHead, "اكتب حاجة") {
		t.Fatalf("the request side is not recorded: %+v", c)
	}
	if c.At == "" {
		t.Fatal("the record must carry its time")
	}
	if err == nil && (c.Model != "m-1" || !strings.Contains(c.RespHead, "رد الموديل")) {
		t.Fatalf("the response side is not recorded: %+v", c)
	}
}
