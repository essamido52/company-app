package app

// Continuation: a run that was live when the process died continues by itself, a step
// that was interrupted leaves a checkpoint inside the step, and a real provider check
// records both sides of the request it made.

import (
	"bytes"
	"context"
	"encoding/json"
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
	// the request must leave room for a free reasoning model to think and still answer
	if !strings.Contains(run.Request, "1024") {
		t.Fatalf("the token cap is too small for a reasoning model: %s", run.Request)
	}
	if !strings.Contains(run.Request, "كلمة واحدة") {
		t.Fatalf("the request must ask for one word: %s", run.Request)
	}
	if run.Content == "" {
		t.Fatalf("the answered text must be recorded: %+v", run)
	}
	// a provider with no account is refused instead of sending anything
	if _, err := g.liveCheckOnce("nope", ""); err == nil {
		t.Fatal("a provider that does not exist must be refused")
	}

	// 200 with no text is a failed check, not a pass: that is a reasoning model that ate
	// the whole cap
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":null,"reasoning":"..."},"finish_reason":"length"}]}`))
	}))
	defer empty.Close()
	g2 := testGW(t)
	setup(g2, []Provider{{ID: "custom", Name: "Custom", Enabled: true, BaseURL: empty.URL}},
		[]Account{{ID: "a1", Provider: "custom", Key: "k", Enabled: true}},
		map[string][]string{"custom": {"m-1"}})
	run2, err2 := g2.liveCheckOnce("custom", "")
	if err2 == nil {
		t.Fatalf("a reply with no text must fail the check: %+v", run2)
	}
	if !strings.Contains(err2.Error(), "length") {
		t.Fatalf("the failure must say the model ran out of room: %v", err2)
	}
}

// Adding an account checks the key with one small request: a wrong key is refused and
// nothing is saved, and the list it read is the one used, so adding costs one request.
func TestAddingAnAccountChecksTheKeyFirst(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":"invalid key"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":"m-1"},{"id":"m-2"}]}`))
	}))
	defer srv.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "custom", Name: "Custom", Enabled: true, BaseURL: srv.URL}}, nil, map[string][]string{})

	w := call(g, "/api/account/add", map[string]any{"Provider": "custom", "Key": "bad"})
	if w.Code != 400 {
		t.Fatalf("a rejected key must be refused at add time, got %d: %s", w.Code, w.Body.String())
	}
	if len(g.Accounts) != 0 {
		t.Fatalf("a refused key must not be saved, got %d accounts", len(g.Accounts))
	}
	w = call(g, "/api/account/add", map[string]any{"Provider": "custom", "Key": "good"})
	if w.Code != 200 {
		t.Fatalf("a working key must be accepted, got %d: %s", w.Code, w.Body.String())
	}
	if len(g.Accounts) != 1 {
		t.Fatalf("the account was not saved: %d", len(g.Accounts))
	}
	if len(g.Models["custom"]) == 0 {
		t.Fatal("the model list read during the check must be kept, not read again")
	}
}

// Every model call is recorded from the gateway itself, whatever the caller: the whole
// request text and the whole response text, with the model, the time and the error.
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

	// the engine path
	txt, _, err := g.chatLLM(context.Background(), "auto", "proj", []Msg{{"user", "اكتب حاجة"}})
	// and the outside-client path, the same way any tool calls the gateway
	b, _ := json.Marshal(map[string]any{"model": "m-1", "messages": []map[string]string{{"role": "user", "content": "من بره"}}})
	req := httptest.NewRequest("POST", "http://127.0.0.1/v1/chat/completions", bytes.NewReader(b))
	rec := httptest.NewRecorder()
	g.Proxy(rec, req)

	calls := g.recentCalls()
	if len(calls) != 2 {
		t.Fatalf("both calls must be recorded, got %d (%v, %v)", len(calls), txt, err)
	}
	outside, engineCall := calls[0], calls[1]
	if !strings.Contains(outside.Request, "من بره") {
		t.Fatalf("the outside request text is not recorded: %+v", outside)
	}
	if outside.Path != "/v1/chat/completions" || outside.Status != 200 {
		t.Fatalf("the outside call must carry its path and status: %+v", outside)
	}
	if !strings.Contains(outside.Response, "رد الموديل") {
		t.Fatalf("the whole response is not recorded: %q", outside.Response)
	}
	if outside.Model != "m-1" || outside.Provider != "custom" || outside.At == "" {
		t.Fatalf("the call must carry its model, provider and time: %+v", outside)
	}
	if !strings.Contains(engineCall.Request, "اكتب حاجة") {
		t.Fatalf("the engine request text is not recorded: %+v", engineCall)
	}
	// a failing call records the error too
	g.mu.Lock()
	g.Accounts = nil
	g.mu.Unlock()
	b2, _ := json.Marshal(map[string]any{"model": "auto", "messages": []map[string]string{{"role": "user", "content": "x"}}})
	rec2 := httptest.NewRecorder()
	g.Proxy(rec2, httptest.NewRequest("POST", "http://127.0.0.1/v1/chat/completions", bytes.NewReader(b2)))
	failed := g.recentCalls()[0]
	if failed.Status < 400 || failed.Err == "" {
		t.Fatalf("a failed call must record its status and error: %+v", failed)
	}
}

// The OpenRouter case: its model list answers 200 for any key, so a check built on it
// accepts garbage. The key is checked at /auth/key, which rejects a wrong one.
func TestOpenRouterWrongKeyIsRefusedAtAdd(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/auth/key"):
			if r.Header.Get("Authorization") != "Bearer sk-or-v1-good" {
				w.WriteHeader(401)
				w.Write([]byte(`{"error":{"message":"No auth credentials found","code":401}}`))
				return
			}
			w.Write([]byte(`{"data":{"label":"mo","usage":0}}`))
		case strings.HasSuffix(r.URL.Path, "/models"):
			// public on purpose: 200 whatever the key is
			w.Write([]byte(`{"data":[{"id":"deepseek/deepseek-chat-v3:free"}]}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "openrouter", Name: "OpenRouter", Enabled: true, BaseURL: srv.URL}}, nil, map[string][]string{})

	w := call(g, "/api/account/add", map[string]any{"Provider": "openrouter", "Key": "sk-or-v1-bad"})
	if w.Code != 400 {
		t.Fatalf("a wrong OpenRouter key must be refused, got %d: %s", w.Code, w.Body.String())
	}
	if len(g.Accounts) != 0 {
		t.Fatalf("a wrong key must not be saved, got %d accounts", len(g.Accounts))
	}
	w = call(g, "/api/account/add", map[string]any{"Provider": "openrouter", "Key": "sk-or-v1-good"})
	if w.Code != 200 {
		t.Fatalf("a real key must be accepted, got %d: %s", w.Code, w.Body.String())
	}
	if len(g.Accounts) != 1 || !g.Accounts[0].Verified {
		t.Fatalf("the account must be saved as verified: %+v", g.Accounts)
	}
	// and the status endpoint shows it, so the screen can say so
	_, st := func() (int, map[string]any) {
		rec := call(g, "/api/status", nil)
		var m map[string]any
		json.Unmarshal(rec.Body.Bytes(), &m)
		return rec.Code, m
	}()
	if accs, _ := st["accounts"].([]any); len(accs) != 1 || accs[0].(map[string]any)["Verified"] != true {
		t.Fatalf("status must carry the verification: %v", st["accounts"])
	}
}

// A provider with no endpoint that rejects a wrong key is saved as "not verified", and
// the answer says so instead of claiming the key is good.
func TestAccountAddSaysUnverifiedWhenNothingChecksTheKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":"m-1"}]}`)) // public list, any key gets 200
	}))
	defer srv.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "custom", Name: "Custom", Enabled: true, BaseURL: srv.URL}}, nil, map[string][]string{})
	rec := call(g, "/api/account/add", map[string]any{"Provider": "custom", "Key": "whatever"})
	if rec.Code != 200 {
		t.Fatalf("the account is saved when nothing rejects the key, got %d: %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	if out["verified"] == true {
		t.Fatalf("an unproven key must never be reported as verified: %v", out)
	}
	if msg, _ := out["message"].(string); !strings.Contains(msg, "من غير تحقق") {
		t.Fatalf("the answer must say the key was not verified: %v", out["message"])
	}
	if len(g.Accounts) != 1 || g.Accounts[0].Verified {
		t.Fatalf("the account is saved without verification: %+v", g.Accounts)
	}
}

// The real check is a model call like any other: it lands in the call log with the same
// fields as a call that came through the gateway.
func TestLivecheckIsRecordedInTheCallLog(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"تم"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "custom", Name: "Custom", Enabled: true, BaseURL: srv.URL}},
		[]Account{{ID: "a1", Provider: "custom", Key: "k", Enabled: true}},
		map[string][]string{"custom": {"m-1"}})
	if _, err := g.liveCheckOnce("custom", ""); err != nil {
		t.Fatal(err)
	}
	calls := g.recentCalls()
	if len(calls) != 1 {
		t.Fatalf("the check must be in the call log, got %d calls", len(calls))
	}
	c := calls[0]
	if c.Path != "/api/livecheck" || c.Status != 200 {
		t.Fatalf("the log entry must carry its path and status: %+v", c)
	}
	if !strings.Contains(c.Request, "m-1") || !strings.Contains(c.Response, "تم") {
		t.Fatalf("the log entry must carry both sides in full: %+v", c)
	}
	if c.Model != "m-1" || c.Provider != "custom" || c.At == "" {
		t.Fatalf("the log entry must carry model, provider and time: %+v", c)
	}
}

// A provider that answers the key check with anything other than 401/403 (google answers
// 400, cloudflare 405) is not saying the key is wrong. The account is kept and marked
// "not verified"; only a 401/403 refuses it.
func TestAddKeepsTheAccountWhenTheCheckIsNotConclusive(t *testing.T) {
	for _, code := range []int{400, 405, 500} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
			w.Write([]byte(`{"error":"not here"}`))
		}))
		g := testGW(t)
		setup(g, []Provider{{ID: "custom", Name: "Custom", Enabled: true, BaseURL: srv.URL}}, nil, map[string][]string{})
		rec := call(g, "/api/account/add", map[string]any{"Provider": "custom", "Key": "a-real-key"})
		if rec.Code != 200 {
			t.Fatalf("%d from the provider must not refuse the key, got %d: %s", code, rec.Code, rec.Body.String())
		}
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		if out["verified"] == true {
			t.Fatalf("%d is not proof of anything: %v", code, out)
		}
		if msg, _ := out["message"].(string); !strings.Contains(msg, "من غير تحقق") {
			t.Fatalf("%d: the answer must say it was saved without verification: %v", code, msg)
		}
		if len(g.Accounts) != 1 {
			t.Fatalf("%d: the account must be saved, got %d", code, len(g.Accounts))
		}
		srv.Close()
	}
	// and 401 still means the key is wrong: refused, nothing saved
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		w.Write([]byte(`{"error":"invalid api key"}`))
	}))
	defer srv.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "custom", Name: "Custom", Enabled: true, BaseURL: srv.URL}}, nil, map[string][]string{})
	rec := call(g, "/api/account/add", map[string]any{"Provider": "custom", "Key": "wrong"})
	if rec.Code != 400 {
		t.Fatalf("a 401 must refuse the key, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(g.Accounts) != 0 {
		t.Fatalf("a rejected key must not be saved, got %d", len(g.Accounts))
	}
}

// Owner decision (Dec 4): a project Mo paused by hand stays paused until he presses Start;
// only a run that was cut off by force (power loss, kill) continues by itself.
func TestHandPausedRunStaysPausedAfterRestart(t *testing.T) {
	g, e := engGW(t, buildLLM(nil))
	s5Project(t, g, "p9", 2)
	writeJSON(e.runsPath(), map[string]RunState{"p9": {Project: "p9", Status: "paused", Item: 1, Text: "x", Updated: "11:00:00"}})
	e.ResumePending()
	time.Sleep(300 * time.Millisecond)
	if s := e.State("p9"); s.Status != "paused" {
		t.Fatalf("a hand-paused run must come back paused and do no work, got %q", s.Status)
	}
	if n := checkpointStates(t, g, "p9"); len(n) != 0 {
		t.Fatalf("a paused run did work: %v", n)
	}
	e.StopAll()
}
