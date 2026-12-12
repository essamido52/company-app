package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 165 (1): "ابدأ" on a project with no SPEC was silent. The engine refuses the start, but
// the owner has to be told why over HTTP, in Arabic, naming what is missing.
func TestZ165RunStartOverHTTPExplainsTheMissingSpec(t *testing.T) {
	llm := func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		return "فهمت", "m1", nil
	}
	g, _ := engGW(t, llm)
	p := pollinationsDefault()
	p.Enabled = true
	setup(g, []Provider{p}, nil, map[string][]string{pollProviderID: {pollModel}})
	// a project that exists but has no SPEC and no approval
	if w := call(g, "/api/chat/send", map[string]string{"project": "p165", "text": "عايز آلة حاسبة"}); w.Code != 200 {
		t.Fatalf("chat %d %s", w.Code, w.Body)
	}
	w := call(g, "/api/run/start", map[string]string{"project": "p165"})
	if w.Code != 400 {
		t.Fatalf("a start with no spec must be refused with a reason, got %d %s", w.Code, w.Body)
	}
	body := w.Body.String()
	for _, want := range []string{"مواصفات", "SPEC"} {
		if !strings.Contains(body, want) {
			t.Fatalf("the refusal must name %q, got %s", want, body)
		}
	}
	// the same reason is available before pressing the button, so the page can show it
	pw := call(g, "/api/run/preflight?project=p165", map[string]string{})
	if pw.Code != 200 {
		t.Fatalf("preflight %d %s", pw.Code, pw.Body)
	}
	if !strings.Contains(pw.Body.String(), `"key":"spec"`) || !strings.Contains(pw.Body.String(), `"ok":false`) {
		t.Fatalf("preflight must list the missing spec step: %s", pw.Body.String())
	}
}

// 165 (2): the free provider makes the chat wait 46 s between replies, and the wait used to
// be completely silent. It is now sent as its own event before it starts.
func TestZ165ChatStreamNamesTheFreeProviderWait(t *testing.T) {
	g, _, _ := pollSetup(t, okPoll)
	oldGap := pollMinGap
	pollMinGap = 2 * time.Second
	t.Cleanup(func() { pollMinGap = oldGap })
	oldSleep := pollSleep
	pollSleep = func(ctx context.Context, d time.Duration) error { time.Sleep(d); return nil }
	t.Cleanup(func() { pollSleep = oldSleep })
	g.P.Root = t.TempDir()
	mux := http.NewServeMux()
	g.registerChatStream(mux)
	send := func() string {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/chat/stream",
			strings.NewReader(`{"Project":"p165","Text":"سلام"}`)))
		return rec.Body.String()
	}
	send() // first call spends the slot
	out := send()
	i := strings.Index(out, `"wait"`)
	if i < 0 {
		t.Fatalf("the wait must be announced, got %q", out)
	}
	if !strings.Contains(out, `"sec":2`) {
		t.Fatalf("the event must say how long the wait is: %q", out)
	}
	if !strings.Contains(out, "٤٦ ثانية") {
		t.Fatalf("the note must be a plain Arabic line about the free limit: %q", out)
	}
	// announced before the answer, not after it
	if d := strings.Index(out, "event: done"); d >= 0 && d < i {
		t.Fatalf("the wait arrived after the reply: %q", out)
	}
}

// 166: the owner waited 91 s before the model was called on a machine whose call log showed
// nothing before it. The chat path now times its own steps and records them, so the next run
// names the step instead of leaving it to guesswork.
func TestZ166ChatPathRecordsItsOwnStepTimings(t *testing.T) {
	g := testGW(t)
	g.P.Root = t.TempDir()
	mux := http.NewServeMux()
	g.registerChatStream(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/chat/stream",
		strings.NewReader(`{"Project":"p166","Text":"سلام"}`)))
	body, err := os.ReadFile(filepath.Join(g.P.Logs(), "update.log"))
	if err != nil {
		t.Fatalf("the run log must exist: %v", err)
	}
	if !strings.Contains(string(body), "chat prep:") {
		t.Fatalf("the chat path must record where its time goes: %s", body)
	}
	for _, want := range []string{"db=", "history=", "context=", "poll_inflight=", "total="} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("the timing line must carry %q: %s", want, body)
		}
	}
}

// 173: the reply was ready in 210 ms but the UI only finished at 83 s, because the
// suggestion pass (which reads project files) ran before the stream closed. The reply must
// not wait for it.
func TestZ173SlowSuggestionsDoNotHoldTheReply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		f, _ := w.(http.Flusher)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"تم\"}}]}\n\n")
		if f != nil {
			f.Flush()
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	g := testGW(t)
	g.P.Root = t.TempDir()
	setup(g, []Provider{{ID: "p", BaseURL: srv.URL, Enabled: true}},
		[]Account{{ID: "a1", Provider: "p", Key: "k", Enabled: true}},
		map[string][]string{"p": {"gpt-4o"}})
	old := chatHintsFn
	chatHintsFn = func(dir, userText, reply string) []chatHint {
		time.Sleep(3 * time.Second) // a big project folder on Windows took 83 s
		return nil
	}
	t.Cleanup(func() { chatHintsFn = old })
	mux := http.NewServeMux()
	g.registerChatStream(mux)
	t0 := time.Now()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/chat/stream",
		strings.NewReader(`{"Project":"p173","Text":"سلام"}`)))
	took := time.Since(t0)
	if took > 2500*time.Millisecond {
		t.Fatalf("the reply waited for the suggestions: %v", took)
	}
	if !strings.Contains(rec.Body.String(), "event: done") {
		t.Fatalf("the reply must still finish: %q", rec.Body.String())
	}
}
