package app

// The per-project budget: requests are counted exactly, tokens only from the
// numbers the provider itself reports, and a project that is over budget is
// refused before anything leaves the machine. The budget is the owner's own, so
// no provider limit is ever invented here.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func quotaGW(t *testing.T, tokensPerCall int) (*Gateway, string) {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/models") {
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "alpha"}}})
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			w.WriteHeader(404)
			return
		}
		var in map[string]any
		json.NewDecoder(r.Body).Decode(&in)
		model, _ := in["model"].(string)
		out := map[string]any{
			"model":   model,
			"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": "answer"}}},
		}
		if tokensPerCall > 0 { // a provider that reports its own token count
			out["usage"] = map[string]int{"prompt_tokens": tokensPerCall / 2, "completion_tokens": tokensPerCall / 2, "total_tokens": tokensPerCall}
		}
		json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(up.Close)
	g := testGW(t)
	setup(g,
		[]Provider{{ID: "custom", Name: "custom", BaseURL: "{base_url}", Enabled: true, LimitScope: "model", RotateAccounts: true}},
		[]Account{{ID: "a1", Provider: "custom", Label: "k1", Key: "good", Enabled: true, Extra: map[string]string{"base_url": up.URL + "/v1"}}},
		map[string][]string{"custom": {"alpha"}})
	mux := http.NewServeMux()
	g.registerQuota(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return g, srv.URL
}

// qpost posts JSON to the quota routes and returns the decoded answer.
func qpost(t *testing.T, base, path string, body any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(base+path, "application/json", strings.NewReader(string(b)))
	if err != nil {
		t.Fatalf("post %s: %v", path, err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func qget(t *testing.T, base, path string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Get(base + path)
	if err != nil {
		t.Fatalf("get %s: %v", path, err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

// proxyAs sends one chat request through the real proxy as a project.
func proxyAs(t *testing.T, g *Gateway, project string) *httptest.ResponseRecorder {
	t.Helper()
	body := `{"model":"alpha","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest("POST", "http://127.0.0.1/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if project != "" {
		req.Header.Set("X-Project", project)
	}
	rec := httptest.NewRecorder()
	g.Proxy(rec, req)
	return rec
}

// A project with no budget behaves exactly as before: nothing is counted, nothing
// is refused.
func TestQuotaNoRuleChangesNothing(t *testing.T) {
	g, _ := quotaGW(t, 0)
	for i := 0; i < 3; i++ {
		if rec := proxyAs(t, g, "free"); rec.Code != 200 {
			t.Fatalf("request %d refused: %d %s", i, rec.Code, rec.Body.String())
		}
	}
	if blocked, st := g.quotaBlock("free"); blocked || st.Project != "" {
		t.Fatalf("a project with no budget must not be blocked: %+v", st)
	}
}

// The request budget stops exactly at the limit, in Arabic, and only for that
// project: a second project keeps working.
func TestQuotaStopsAtRequestLimit(t *testing.T) {
	g, base := quotaGW(t, 0)
	if _, out := qpost(t, base, "/api/quota/set", map[string]any{"project": "p1", "max_requests": 2}); out["error"] != nil {
		t.Fatalf("set failed: %v", out["error"])
	}
	if rec := proxyAs(t, g, "p1"); rec.Code != 200 {
		t.Fatalf("first request must pass: %d", rec.Code)
	}
	if rec := proxyAs(t, g, "p1"); rec.Code != 200 {
		t.Fatalf("second request must pass: %d", rec.Code)
	}
	rec := proxyAs(t, g, "p1")
	if rec.Code != 429 {
		t.Fatalf("the third request must be refused with 429, got %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "ميزانية") {
		t.Fatalf("the refusal must be in Arabic and name the budget: %s", rec.Body.String())
	}
	if rec.Header().Get("X-Quota") != "full" {
		t.Fatalf("the refusal must carry X-Quota: full, got %q", rec.Header().Get("X-Quota"))
	}
	// another project is untouched
	if rec := proxyAs(t, g, "p2"); rec.Code != 200 {
		t.Fatalf("another project must not be affected: %d", rec.Code)
	}
	// and the counter is what stopped it
	q := g.quotaFor("p1")
	if q == nil || q.UsedReq != 2 {
		t.Fatalf("the counter must stop at the limit, got %+v", q)
	}
}

// Tokens are counted from the provider's own usage numbers, and a token budget
// stops the project too.
func TestQuotaCountsProviderReportedTokens(t *testing.T) {
	g, base := quotaGW(t, 60)
	if _, out := qpost(t, base, "/api/quota/set", map[string]any{"project": "pt", "max_tokens": 100}); out["error"] != nil {
		t.Fatalf("set failed: %v", out["error"])
	}
	if rec := proxyAs(t, g, "pt"); rec.Code != 200 {
		t.Fatalf("first request must pass: %d %s", rec.Code, rec.Body.String())
	}
	if q := g.quotaFor("pt"); q.UsedTokens != 60 {
		t.Fatalf("the provider's reported tokens must be counted, got %+v", q)
	}
	if rec := proxyAs(t, g, "pt"); rec.Code != 200 {
		t.Fatalf("second request must pass: %d", rec.Code)
	}
	if q := g.quotaFor("pt"); q.UsedTokens != 120 {
		t.Fatalf("tokens must add up, got %+v", q)
	}
	rec := proxyAs(t, g, "pt")
	if rec.Code != 429 || !strings.Contains(rec.Body.String(), "ميزانية") {
		t.Fatalf("over the token budget must refuse: %d %s", rec.Code, rec.Body.String())
	}
}

// 80% is a warning, not a block: the run keeps going and the state says warn.
func TestQuotaWarnsAtEightyPercent(t *testing.T) {
	g, base := quotaGW(t, 0)
	if _, out := qpost(t, base, "/api/quota/set", map[string]any{"project": "pw", "max_requests": 10}); out["error"] != nil {
		t.Fatalf("set failed: %v", out["error"])
	}
	for i := 0; i < 8; i++ {
		if rec := proxyAs(t, g, "pw"); rec.Code != 200 {
			t.Fatalf("request %d must pass below the limit: %d", i, rec.Code)
		}
	}
	st := g.quotaFor("pw").state()
	if st.Level != "warn" || st.Percent != 80 || !strings.Contains(st.Message, "80%") {
		t.Fatalf("80%% must be a warning: %+v", st)
	}
	if blocked, _ := g.quotaBlock("pw"); blocked {
		t.Fatal("a warning must never block")
	}
}

// The endpoints: the list carries the help text that says the budget is the
// owner's and that we do not invent provider limits, and a bad value is refused.
func TestQuotaEndpoints(t *testing.T) {
	g, base := quotaGW(t, 0)

	code, out := qpost(t, base, "/api/quota/set", map[string]any{"project": "pe", "max_requests": -5})
	if code != 400 || out["error"] == nil {
		t.Fatalf("a negative budget must be refused: %d %v", code, out)
	}
	code, out = qpost(t, base, "/api/quota/set", map[string]any{"project": "pe", "max_requests": 5, "period": "week"})
	if code != 400 {
		t.Fatalf("an unknown period must be refused: %d %v", code, out)
	}
	code, out = qpost(t, base, "/api/quota/set", map[string]any{"project": "pe", "max_requests": 5, "period": "total"})
	if code != 200 || out["error"] != nil {
		t.Fatalf("a good budget must save: %d %v", code, out)
	}
	help, _ := out["help"].(string)
	if !strings.Contains(help, "مش حد من المزود") || !strings.Contains(help, "80%") {
		t.Fatalf("the help text must say whose budget this is and the 80%% warning: %q", help)
	}
	code, out = qget(t, base, "/api/quota")
	if code != 200 || out["error"] != nil {
		t.Fatalf("list failed: %d %v", code, out)
	}
	if _, ok := out["quotas"]; !ok {
		t.Fatalf("the list must carry the quotas: %v", out)
	}
	// setting zero clears the rule
	if _, out := qpost(t, base, "/api/quota/set", map[string]any{"project": "pe", "max_requests": 0}); out["error"] != nil {
		t.Fatalf("clearing failed: %v", out["error"])
	}
	if g.quotaFor("pe") != nil {
		t.Fatal("zero budget must drop the rule")
	}
	// reset puts the counters back to zero
	qpost(t, base, "/api/quota/set", map[string]any{"project": "pe", "max_requests": 5})
	proxyAs(t, g, "pe")
	if _, out := qpost(t, base, "/api/quota/reset", map[string]any{"project": "pe"}); out["error"] != nil {
		t.Fatalf("reset failed: %v", out["error"])
	}
	if q := g.quotaFor("pe"); q.UsedReq != 0 {
		t.Fatalf("reset must zero the counter, got %+v", q)
	}
}

// A day period starts a fresh counter on a new day instead of carrying yesterday.
func TestQuotaDailyRollsOver(t *testing.T) {
	g, base := quotaGW(t, 0)
	qpost(t, base, "/api/quota/set", map[string]any{"project": "pd", "max_requests": 1})
	proxyAs(t, g, "pd")
	if q := g.quotaFor("pd"); q.UsedReq != 1 {
		t.Fatalf("counted: %+v", q)
	}
	s := g.quotaS()
	s.mu.Lock()
	s.rules["pd"].Day = "2000-01-01" // pretend the counter belongs to an old day
	s.mu.Unlock()
	if q := g.quotaFor("pd"); q.UsedReq != 0 || q.Day != quotaToday() {
		t.Fatalf("a new day must reset the day counters: %+v", q)
	}
	// a "total" budget never resets
	qpost(t, base, "/api/quota/set", map[string]any{"project": "ptot", "max_requests": 1, "period": "total"})
	proxyAs(t, g, "ptot")
	s.mu.Lock()
	s.rules["ptot"].Day = "2000-01-01"
	s.mu.Unlock()
	if q := g.quotaFor("ptot"); q.UsedReq != 1 {
		t.Fatalf("a total budget must not reset: %+v", q)
	}
}

// A streamed request counts exactly like a plain one: one request against the
// budget, and the token count the provider sends inside the stream.
func quotaStreamGW(t *testing.T) *Gateway {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "alpha"}}})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		for _, chunk := range []string{
			`data: {"choices":[{"delta":{"content":"an"}}]}`,
			`data: {"choices":[{"delta":{"content":"swer"}}]}`,
			`data: {"choices":[],"usage":{"prompt_tokens":20,"completion_tokens":25,"total_tokens":45}}`,
			`data: [DONE]`,
		} {
			w.Write([]byte(chunk + "\n\n"))
			if fl != nil {
				fl.Flush()
			}
		}
	}))
	t.Cleanup(up.Close)
	g := testGW(t)
	setup(g,
		[]Provider{{ID: "custom", Name: "custom", BaseURL: "{base_url}", Enabled: true, LimitScope: "model", RotateAccounts: true}},
		[]Account{{ID: "a1", Provider: "custom", Label: "k1", Key: "good", Enabled: true, Extra: map[string]string{"base_url": up.URL + "/v1"}}},
		map[string][]string{"custom": {"alpha"}})
	mux := http.NewServeMux()
	g.registerQuota(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	if _, out := qpost(t, srv.URL, "/api/quota/set", map[string]any{"project": "ps", "max_tokens": 100}); out["error"] != nil {
		t.Fatalf("set failed: %v", out["error"])
	}
	return g
}

func proxyStream(t *testing.T, g *Gateway, project string) *httptest.ResponseRecorder {
	t.Helper()
	body := `{"model":"alpha","stream":true,"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest("POST", "http://127.0.0.1/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Project", project)
	rec := httptest.NewRecorder()
	g.Proxy(rec, req)
	return rec
}

func TestQuotaCountsStreamingRequests(t *testing.T) {
	g := quotaStreamGW(t)
	rec := proxyStream(t, g, "ps")
	if rec.Code != 200 {
		t.Fatalf("stream must pass: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"an"`) || !strings.Contains(rec.Body.String(), `"swer"`) {
		t.Fatalf("the stream must reach the client unchanged, got %q", rec.Body.String())
	}
	q := g.quotaFor("ps")
	if q.UsedReq != 1 {
		t.Fatalf("a streamed request must count against the request budget, got %+v", q)
	}
	if q.UsedTokens != 45 {
		t.Fatalf("the usage chunk inside the stream must be counted, got %+v", q)
	}
	// and it must stop the project when the budget is spent
	proxyStream(t, g, "ps")
	proxyStream(t, g, "ps")
	rec = proxyStream(t, g, "ps")
	if rec.Code != 429 {
		t.Fatalf("over budget must refuse a stream too: %d %s", rec.Code, rec.Body.String())
	}
}

func TestQuotaStreamWithoutUsageStillCountsTheRequest(t *testing.T) {
	g := testGW(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "alpha"}}})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	t.Cleanup(up.Close)
	setup(g,
		[]Provider{{ID: "custom", Name: "custom", BaseURL: "{base_url}", Enabled: true, LimitScope: "model", RotateAccounts: true}},
		[]Account{{ID: "a1", Provider: "custom", Label: "k1", Key: "good", Enabled: true, Extra: map[string]string{"base_url": up.URL + "/v1"}}},
		map[string][]string{"custom": {"alpha"}})
	mux := http.NewServeMux()
	g.registerQuota(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	qpost(t, srv.URL, "/api/quota/set", map[string]any{"project": "pn", "max_tokens": 100, "max_requests": 5})
	proxyStream(t, g, "pn")
	q := g.quotaFor("pn")
	if q.UsedReq != 1 || q.UsedTokens != 0 {
		t.Fatalf("no usage in the stream means tokens stay 0 but the request counts, got %+v", q)
	}
}
