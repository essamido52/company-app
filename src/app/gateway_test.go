package app

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testGW(t *testing.T) *Gateway {
	t.Helper()
	g, err := newGateway(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g.updateSrcOverride = true // tests run their own update server
	// registered after t.TempDir(), so it runs before the folder is removed
	t.Cleanup(g.waitBackground)
	return g
}

func ok(model string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		json.Unmarshal(b, &m)
		json.NewEncoder(w).Encode(map[string]any{"model": m["model"], "auth": r.Header.Get("Authorization"), "choices": []any{}})
	}
}

func setup(g *Gateway, provs []Provider, accs []Account, models map[string][]string) {
	g.Providers = provs
	g.Accounts = accs
	g.Models = models
}

func post(g *Gateway, model string, stream bool) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]any{"model": model, "stream": stream, "messages": []any{map[string]string{"role": "user", "content": "hi"}}})
	r := localReq("POST", "http://127.0.0.1/v1/chat/completions", bytes.NewReader(b))
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	return w
}

// account-wide limit: 429 on account A -> the next account of the same provider takes over.
func TestAccountLimitSwitchesToNextAccount(t *testing.T) {
	var aHits, bHits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("Authorization"), "KEY-A") {
			atomic.AddInt32(&aHits, 1)
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(429)
			return
		}
		atomic.AddInt32(&bHits, 1)
		ok("x")(w, r)
	}))
	defer srv.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "p", BaseURL: srv.URL, Enabled: true, LimitScope: "account", RotateAccounts: true, CooldownSec: 60}},
		[]Account{{ID: "a", Provider: "p", Label: "A", Key: "KEY-A", Enabled: true}, {ID: "b", Provider: "p", Label: "B", Key: "KEY-B", Enabled: true}},
		map[string][]string{"p": {"qwen3-coder-480b", "deepseek-v3"}})
	for i := 0; i < 3; i++ {
		w := post(g, "auto", false)
		if w.Code != 200 || w.Header().Get("X-Gateway-Account") != "B" {
			t.Fatalf("call %d: code %d acct %s", i, w.Code, w.Header().Get("X-Gateway-Account"))
		}
	}
	if aHits != 1 { // account A was hit once, then skipped (whole account in cooldown, other model too)
		t.Fatalf("A hit %d times, want 1", aHits)
	}
}

// per-model limit: model 1 limited -> model 2 of the SAME account is used, account stays active.
func TestModelLimitSwitchesModelInSameAccount(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "qwen3-coder-480b") {
			w.WriteHeader(429)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(b))
		ok("x")(w, r)
	}))
	defer srv.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "p", BaseURL: srv.URL, Enabled: true, LimitScope: "model", RotateAccounts: true, CooldownSec: 60}},
		[]Account{{ID: "a", Provider: "p", Label: "A", Key: "K", Enabled: true}},
		map[string][]string{"p": {"qwen3-coder-480b", "deepseek-v3"}})
	w := post(g, "auto", false)
	if w.Code != 200 || w.Header().Get("X-Gateway-Model") != "deepseek-v3" {
		t.Fatalf("code %d model %s", w.Code, w.Header().Get("X-Gateway-Model"))
	}
}

// all strong models limited -> 503 with Arabic message and Retry-After, weak model is NOT used for code.
func TestAllStrongExhaustedPausesAndNeverFallsToWeak(t *testing.T) {
	var weakHit int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "llama-3.2-3b") {
			atomic.AddInt32(&weakHit, 1)
			w.WriteHeader(200)
			return
		}
		w.Header().Set("Retry-After", "90")
		w.WriteHeader(429)
	}))
	defer srv.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "p", BaseURL: srv.URL, Enabled: true, LimitScope: "account", RotateAccounts: true}},
		[]Account{{ID: "a", Provider: "p", Label: "A", Key: "K", Enabled: true}},
		map[string][]string{"p": {"deepseek-v3", "llama-3.2-3b-instruct"}})
	w := post(g, "auto", false)
	if w.Code != 503 || w.Header().Get("Retry-After") == "" || !strings.Contains(w.Body.String(), "الشغل واقف") {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	if weakHit != 0 {
		t.Fatal("weak model received code request")
	}
	// auto-light is allowed to use the weak model (and it is in its own scope: account cooldown applies, so clear it)
	g.cool = map[string]time.Time{}
	w = post(g, "auto-light", false)
	if weakHit != 1 {
		t.Fatalf("weak model not used for light task (code %d)", w.Code)
	}
}

// opt-in provider: only the first account is used unless rotation is enabled.
func TestOptInProviderUsesOnlyFirstAccount(t *testing.T) {
	var bHit int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("Authorization"), "KEY-B") {
			atomic.AddInt32(&bHit, 1)
			ok("x")(w, r)
			return
		}
		w.WriteHeader(429)
	}))
	defer srv.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "groq", BaseURL: srv.URL, Enabled: true, LimitScope: "account", RotateAccounts: false}},
		[]Account{{ID: "a", Provider: "groq", Label: "A", Key: "KEY-A", Enabled: true}, {ID: "b", Provider: "groq", Label: "B", Key: "KEY-B", Enabled: true}},
		map[string][]string{"groq": {"deepseek-v3"}})
	if w := post(g, "auto", false); w.Code != 503 || bHit != 0 {
		t.Fatalf("code %d bHit %d", w.Code, bHit)
	}
	g.Providers[0].RotateAccounts = true
	g.cool = map[string]time.Time{}
	if w := post(g, "auto", false); w.Code != 200 || bHit != 1 {
		t.Fatalf("after opt-in: code %d bHit %d", w.Code, bHit)
	}
}

// rejected key -> account marked invalid and skipped; provider failover continues.
func TestInvalidKeyIsSkippedAndNextProviderUsed(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	good := httptest.NewServer(http.HandlerFunc(ok("x")))
	defer bad.Close()
	defer good.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "p1", BaseURL: bad.URL, Enabled: true, LimitScope: "account", RotateAccounts: true}, {ID: "p2", BaseURL: good.URL, Enabled: true, LimitScope: "account", RotateAccounts: true}},
		[]Account{{ID: "a", Provider: "p1", Label: "A", Key: "K1", Enabled: true}, {ID: "b", Provider: "p2", Label: "B", Key: "K2", Enabled: true}},
		map[string][]string{"p1": {"deepseek-v3"}, "p2": {"deepseek-v3"}})
	w := post(g, "auto", false)
	if w.Code != 200 || w.Header().Get("X-Gateway-Provider") != "p2" || !g.acc["a"].Invalid {
		t.Fatalf("code %d prov %s", w.Code, w.Header().Get("X-Gateway-Provider"))
	}
}

// a malformed request (400 from the upstream) is returned as-is, not retried on every account.
func TestClientErrorNotRetried(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.WriteHeader(400)
		w.Write([]byte(`{"error":"bad"}`))
	}))
	defer srv.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "p", BaseURL: srv.URL, Enabled: true, LimitScope: "account", RotateAccounts: true}},
		[]Account{{ID: "a", Provider: "p", Label: "A", Key: "K", Enabled: true}, {ID: "b", Provider: "p", Label: "B", Key: "K2", Enabled: true}},
		map[string][]string{"p": {"deepseek-v3"}})
	w := post(g, "auto", false)
	if w.Code != 400 || hits != 1 {
		t.Fatalf("code %d hits %d", w.Code, hits)
	}
}

// streaming is passed through chunk by chunk.
func TestStreamingPassThrough(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, s := range []string{"data: one\n\n", "data: two\n\n", "data: [DONE]\n\n"} {
			io.WriteString(w, s)
			w.(http.Flusher).Flush()
		}
	}))
	defer srv.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "p", BaseURL: srv.URL, Enabled: true, LimitScope: "account", RotateAccounts: true}},
		[]Account{{ID: "a", Provider: "p", Label: "A", Key: "K", Enabled: true}},
		map[string][]string{"p": {"deepseek-v3"}})
	w := post(g, "auto", true)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "data: two") || !strings.Contains(w.Body.String(), "[DONE]") {
		t.Fatalf("bad stream: %q", w.Body.String())
	}
}

// exact model request goes only to that model; account failover still applies.
func TestExplicitModel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(ok("x")))
	defer srv.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "p", BaseURL: srv.URL, Enabled: true, LimitScope: "account", RotateAccounts: true}},
		[]Account{{ID: "a", Provider: "p", Label: "A", Key: "K", Enabled: true}},
		map[string][]string{"p": {"deepseek-v3", "qwen3-coder-480b"}})
	w := post(g, "p|qwen3-coder-480b", false)
	if w.Code != 200 || w.Header().Get("X-Gateway-Model") != "qwen3-coder-480b" {
		t.Fatalf("code %d model %s", w.Code, w.Header().Get("X-Gateway-Model"))
	}
}

// keys are encrypted at rest, never in the plain config or the log; round trip works.
func TestKeysEncryptedAndNotLogged(t *testing.T) {
	g := testGW(t)
	g.Accounts = []Account{{ID: "a", Provider: "p", Label: "A", Key: "sk-SECRETSECRET123456", Enabled: true}}
	if err := g.saveAccounts(); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(g.P.Accounts())
	if bytes.Contains(raw, []byte("SECRETSECRET")) {
		t.Fatal("key in plain text on disk")
	}
	g2, err := newGateway(g.P.Root)
	if err != nil || len(g2.Accounts) != 1 || g2.Accounts[0].Key != "sk-SECRETSECRET123456" {
		t.Fatalf("round trip failed: %v", err)
	}
	// upstream error body that echoes the key must be redacted in what we return/log
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		io.WriteString(w, "bad key sk-SECRETSECRET123456")
	}))
	defer srv.Close()
	setup(g, []Provider{{ID: "p", BaseURL: srv.URL, Enabled: true, LimitScope: "account", RotateAccounts: true}}, g.Accounts, map[string][]string{"p": {"deepseek-v3"}})
	w := post(g, "auto", false)
	if strings.Contains(w.Body.String(), "SECRETSECRET") {
		t.Fatal("key leaked in response")
	}
	files, _ := filepath.Glob(filepath.Join(g.P.Logs(), "*"))
	for _, f := range files {
		b, _ := os.ReadFile(f)
		if bytes.Contains(b, []byte("SECRETSECRET")) {
			t.Fatal("key in log")
		}
	}
	st, _ := json.Marshal(g.acc)
	if bytes.Contains(st, []byte("SECRETSECRET")) {
		t.Fatal("key in state")
	}
}

// other websites must not be able to drive the local gateway.
func TestGuardBlocksForeignOriginAndHost(t *testing.T) {
	g := testGW(t)
	r := localReq("GET", "http://evil.example/api/status", nil)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("foreign host: %d", w.Code)
	}
	r = localReq("POST", "http://127.0.0.1:8787/api/models/refresh", nil)
	r.Header.Set("Origin", "https://evil.example")
	w = httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("foreign origin: %d", w.Code)
	}
}

// the model list is read live from the provider and only free models are kept.
func TestModelDiscoveryFreeFilter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":[{"id":"a/b:free"},{"id":"c/d"},{"id":"models/gemini-x"}]}`)
	}))
	defer srv.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "or", BaseURL: srv.URL, Enabled: true, FreeFilter: "openrouter_free"}, {ID: "gg", BaseURL: srv.URL, Enabled: true, FreeFilter: "all"}},
		[]Account{{ID: "a", Provider: "or", Key: "K", Enabled: true}, {ID: "b", Provider: "gg", Key: "K", Enabled: true}}, map[string][]string{})
	g.RefreshModels()
	if len(g.Models["or"]) != 1 || g.Models["or"][0] != "a/b:free" {
		t.Fatalf("or: %v", g.Models["or"])
	}
	if len(g.Models["gg"]) != 3 || g.Models["gg"][2] != "gemini-x" {
		t.Fatalf("gg: %v", g.Models["gg"])
	}
}

func TestTierRules(t *testing.T) {
	g := testGW(t)
	cases := map[string]int{
		"deepseek-v3": 1, "qwen3-coder-480b": 1, "gemini-2.5-flash": 2, "llama-3.3-70b-instruct": 2,
		"llama-3.2-3b-instruct": 9, "gemini-2.5-flash-lite": 9, "text-embedding-3": -1, "random-thing": 0, "llama-guard-3": -1,
	}
	for m, want := range cases {
		if got := g.tierOf(m); got != want {
			t.Errorf("%s: tier %d want %d", m, got, want)
		}
	}
}

// cooldowns survive a restart (the pause is remembered).
func TestStatePersists(t *testing.T) {
	g := testGW(t)
	g.cool["acct:a"] = time.Now().Add(time.Hour)
	g.saveState()
	g2, _ := newGateway(g.P.Root)
	if g2.cool["acct:a"].IsZero() {
		t.Fatal("cooldown lost")
	}
}

// rules and relevant lessons are injected into the request a model receives when X-Project is set.
func TestRulesAndLessonsInjected(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = string(b)
		ok("x")(w, r)
	}))
	defer srv.Close()
	g := testGW(t)
	os.MkdirAll(filepath.Join(g.P.Root, "projects", "shop"), 0o755)
	os.WriteFile(filepath.Join(g.P.Root, "projects", "shop", "rules.md"), []byte("RULE-SHOP-ONLY: use cents"), 0o644)
	g.Mem.AddLesson(Lesson{Cause: "SQL string concatenation", Signature: "sqli", Rule: "never concatenate SQL"})
	g.Mem.AddLesson(Lesson{Cause: "unrelated button color", Signature: "btn", Rule: "blue"})
	setup(g, []Provider{{ID: "p", BaseURL: srv.URL, Enabled: true, LimitScope: "account", RotateAccounts: true}},
		[]Account{{ID: "a", Provider: "p", Label: "A", Key: "K", Enabled: true}}, map[string][]string{"p": {"deepseek-v3"}})
	b, _ := json.Marshal(map[string]any{"model": "auto", "messages": []any{map[string]string{"role": "user", "content": "write SQL query for users"}}})
	r := localReq("POST", "http://127.0.0.1/v1/chat/completions", bytes.NewReader(b))
	r.Header.Set("X-Project", "shop")
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(got, "RULE-SHOP-ONLY") || !strings.Contains(got, "ممنوع TODO") || !strings.Contains(got, "never concatenate SQL") || strings.Contains(got, "unrelated button") {
		t.Fatalf("code %d upstream body: %s", w.Code, got)
	}
	r = localReq("POST", "http://127.0.0.1/v1/chat/completions", bytes.NewReader(b))
	r.Header.Set("X-Project", "../x")
	w = httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatalf("bad project name accepted: %d", w.Code)
	}
}

// Mo must never pick a model: the app tracks the active model by itself and shows it.
func TestActiveModelTrackedAndReported(t *testing.T) {
	g := testGW(t)
	a := Account{ID: "a1", Provider: "custom", Label: "x", Enabled: true}
	g.acc = map[string]*accState{}
	g.markOK(a, Provider{ID: "custom"}, "gc/gemini-3.1-pro-preview")
	g.mu.Lock()
	got, gotP := g.lastUsed, g.lastUsedProv
	g.mu.Unlock()
	if got != "gc/gemini-3.1-pro-preview" || gotP != "custom" {
		t.Fatalf("%q %q", got, gotP)
	}
	// it survives a restart through the state file
	g.saveState()
	g2, err := newGateway(g.P.Root)
	if err != nil {
		t.Fatal(err)
	}
	if g2.lastUsed != "gc/gemini-3.1-pro-preview" {
		t.Fatal("active model must persist across restarts")
	}
}

// TestHandleStatusNeverHangs locks the 0.5.x double-lock regression: handleStatus
// used to take g.mu twice (deferred lock at the top plus a second pair for the
// active-model card), so the very first /api/status call deadlocked forever,
// froze the dashboard, and starved the auto-update loop of the mutex.
func TestHandleStatusNeverHangs(t *testing.T) {
	g := testGW(t)
	srv := httptest.NewServer(g.Handler())
	defer srv.Close()
	cl := &http.Client{Timeout: 5 * time.Second}
	for i := 0; i < 3; i++ { // repeated calls: the deadlock hit on the first one
		resp, err := cl.Get(srv.URL + "/api/status")
		if err != nil {
			t.Fatalf("call %d: /api/status did not answer: %v", i, err)
		}
		io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("call %d: status %d", i, resp.StatusCode)
		}
	}
}

// TestProjectsHidesSelftestRuns locks the rule that internal self-test projects
// stay on disk (their lessons and errors matter) but never appear in the user's UI.
func TestProjectsHidesSelftestRuns(t *testing.T) {
	g := testGW(t)
	m := openTestStore(t, g.P.Root)
	g.Mem = m
	for _, name := range []string{"calc", "myshop", "selftest-20261201-213306"} {
		if err := os.MkdirAll(filepath.Join(g.P.Root, "projects", name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	r := localReq("GET", "http://127.0.0.1/api/projects", nil)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var out []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 {
		t.Fatalf("selftest leaked into the project list: %+v", out)
	}
	for _, p := range out {
		if strings.HasPrefix(p["name"].(string), "selftest-") {
			t.Fatalf("selftest leaked: %+v", p)
		}
	}
	// the directory itself must still be on disk
	if _, err := os.Stat(filepath.Join(g.P.Root, "projects", "selftest-20261201-213306")); err != nil {
		t.Fatal("selftest project must stay on disk")
	}
}

// localReq builds a request as the local app would send it: loopback remote
// address, so the gateway key guard stays out of the way. A test that means a
// remote client sets RemoteAddr itself afterwards.
func localReq(method, target string, body io.Reader) *http.Request {
	r := httptest.NewRequest(method, target, body)
	r.RemoteAddr = "127.0.0.1:5555"
	return r
}
