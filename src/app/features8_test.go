package app

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNightWindow(t *testing.T) {
	now := time.Date(2026, 12, 2, 23, 30, 0, 0, time.Local)
	if !inNightWindow(now, "22:00", "06:00") {
		t.Fatal("23:30 must be inside 22:00-06:00")
	}
	if inNightWindow(time.Date(2026, 12, 2, 12, 0, 0, 0, time.Local), "22:00", "06:00") {
		t.Fatal("noon must be outside 22:00-06:00")
	}
	if !inNightWindow(time.Date(2026, 12, 2, 12, 0, 0, 0, time.Local), "08:00", "18:00") {
		t.Fatal("noon must be inside 08:00-18:00")
	}
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if g.nightPaused() {
		t.Fatal("night mode off by default must not pause")
	}
	g.settings.NightMode = true
	g.settings.NightStart, g.settings.NightEnd = "00:00", "01:00"
	g.Now = func() time.Time { return time.Date(2026, 12, 2, 12, 0, 0, 0, time.Local) }
	if !g.nightPaused() {
		t.Fatal("outside the window must pause")
	}
}

func TestDailyReportAndErrorSearch(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g.usage["p1/m1"] = 5
	os.MkdirAll(g.P.Logs(), 0o755)
	os.WriteFile(filepath.Join(g.P.Logs(), "gateway-"+g.now().Format("2006-01-02")+".jsonl"),
		[]byte("{\"kind\":\"error\",\"text\":\"boom\"}\n"), 0o644)
	p := g.writeDailyReport("")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "p1/m1: 5") || !strings.Contains(string(b), "boom") {
		t.Fatalf("report missing usage/errors:\n%s", b)
	}
	if len(g.searchErrorLog("boom")) == 0 {
		t.Fatal("error search must find the line")
	}
}

func TestBackupConfig(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(g.P.Config(), 0o755)
	os.WriteFile(g.P.Providers(), []byte(`{"x":1}`), 0o644)
	p, err := g.backupConfig()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal("backup zip missing")
	}
}

func TestPaidModelExcluded(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	setup(g, []Provider{{ID: "p1", Name: "p1", BaseURL: "http://x/v1", Enabled: true, LimitScope: "account", CooldownSec: 60}},
		[]Account{{ID: "a1", Provider: "p1", Label: "k", Key: "K", Enabled: true}},
		map[string][]string{"p1": {"free-m", "paid-m"}})
	g.blockPaid(g.Providers[0], "paid-m", "test")
	cs := g.candidates("free-m")
	csAll := g.candidates("paid-m")
	if len(csAll) != 0 {
		t.Fatal("explicit request for a paid model must return nothing")
	}
	for _, c := range cs {
		if c.Model == "paid-m" {
			t.Fatal("paid model must never be a candidate")
		}
	}
	found := false
	for _, c := range cs {
		if c.Model == "free-m" {
			found = true
		}
	}
	if !found {
		t.Fatal("free model must stay")
	}
	// persisted
	g.saveState()
	g2, err := newTestGateway(t, g.P.Root)
	if err != nil {
		t.Fatal(err)
	}
	if !g2.paidBlocked["p1/paid-m"] {
		t.Fatal("paid block must persist")
	}
}

// handoff11: billing detection is per provider and never confuses rate limits with payments.
func TestPaidModelSignalPerProvider(t *testing.T) {
	cases := []struct {
		prov   string
		status int
		body   string
		want   bool
	}{
		{"cloudflare", 403, `{"errors":[{"code":5035,"message":"This model requires a Workers Paid plan. See pricing for details."}]}`, true}, // doc-confirmed
		{"cloudflare", 403, `{"errors":[{"code":5016,"message":"User has not agreed to Llama3.2 model terms"}]}`, false},                      // model denial, not billing
		{"cloudflare", 403, `{"errors":[{"code":3023,"message":"Service unavailable for account"}]}`, false},                                  // account blocked, not billing
		{"openrouter", 429, `{"error":{"code":429,"message":"Rate limit exceeded"}}`, false},                                                  // rate limit is never billing
		{"google", 429, `{"error":{"code":429,"message":"Resource exhausted"}}`, false},
		{"groq", 429, `{"error":{"message":"Rate limit reached"}}`, false},
	}
	for _, tc := range cases {
		if _, got := paidModelSignal(tc.prov, tc.status, tc.body); got != tc.want {
			t.Errorf("paidModelSignal(%s,%d) = %v, want %v", tc.prov, tc.status, got, tc.want)
		}
	}
}

func TestClassifyPerProviderBilling(t *testing.T) {
	mk := func(id string) (*Gateway, candidate) {
		g, err := newTestGateway(t, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		p := Provider{ID: id, Name: id, CooldownSec: 60}
		a := Account{ID: "a1", Label: "a1", Enabled: true}
		return g, candidate{Prov: p, Acc: a, Model: "m1"}
	}
	// cloudflare paid-plan model: blocked, account key stays valid
	g, c := mk("cloudflare")
	g.classify(c, 403, http.Header{}, `{"errors":[{"code":5035,"message":"This model requires a Workers Paid plan"}]}`)
	if !g.paidBlocked["cloudflare/m1"] {
		t.Fatal("cloudflare paid-plan model must be blocked")
	}
	g.mu.Lock()
	st := g.acc["a1"]
	g.mu.Unlock()
	if st != nil && st.Invalid {
		t.Fatal("cloudflare paid-plan 403 must not invalidate the account key")
	}
	// huggingface 402: free monthly credits reset, so the model must NOT be blocked
	g, c = mk("huggingface")
	g.classify(c, 402, http.Header{}, `{"error":"You have reached the free monthly usage limit"}`)
	if g.paidBlocked["huggingface/m1"] {
		t.Fatal("huggingface 402 must not block the model: free credits reset monthly")
	}
	// openrouter 402: model blocked
	g, c = mk("openrouter")
	g.classify(c, 402, http.Header{}, `{"error":{"code":402,"message":"Insufficient credits"}}`)
	if !g.paidBlocked["openrouter/m1"] {
		t.Fatal("openrouter 402 must block the model")
	}
	time.Sleep(100 * time.Millisecond) // let the async state save finish before TempDir cleanup
}

// handoff11b: unusable models (not found / no access for this key) are dropped from
// the real error, never from a fixed list; keys and rate limits are never dropped.
func TestClassifyDropsUnusableModels(t *testing.T) {
	mk := func(id string) (*Gateway, candidate) {
		g, err := newTestGateway(t, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		p := Provider{ID: id, Name: id, CooldownSec: 60}
		a := Account{ID: "a1", Label: "a1", Enabled: true}
		return g, candidate{Prov: p, Acc: a, Model: "m1"}
	}
	// 404: model gone for good
	g, c := mk("openrouter")
	g.classify(c, 404, http.Header{}, `{"error":{"code":404,"message":"No endpoints found"}}`)
	if !g.dropped["openrouter/m1"] {
		t.Fatal("404 must drop the model")
	}
	// cloudflare 403 terms not agreed: drop the model, keep the key
	g, c = mk("cloudflare")
	g.classify(c, 403, http.Header{}, `{"errors":[{"code":5016,"message":"User has not agreed to Llama3.2 model terms"}]}`)
	if !g.dropped["cloudflare/m1"] {
		t.Fatal("cloudflare 5016 must drop the model")
	}
	g.mu.Lock()
	st := g.acc["a1"]
	g.mu.Unlock()
	if st != nil && st.Invalid {
		t.Fatal("cloudflare 5016 must not invalidate the key")
	}
	// generic 400 with model_not_found body: drop (heuristic)
	g, c = mk("groq")
	g.classify(c, 400, http.Header{}, `{"error":{"message":"The model 'm1' does not exist","code":"model_not_found"}}`)
	if !g.dropped["groq/m1"] {
		t.Fatal("400 model_not_found must drop the model")
	}
	// 429 never drops anything
	g, c = mk("groq")
	g.classify(c, 429, http.Header{}, `{"error":{"message":"Rate limit reached"}}`)
	if g.dropped["groq/m1"] || g.paidBlocked["groq/m1"] {
		t.Fatal("429 must never drop or block a model")
	}
	// dropped models are excluded from candidates like paid ones
	if cs := g.candidates("m1"); len(cs) != 0 {
		t.Fatal("dropped model must not be a candidate")
	}
	time.Sleep(100 * time.Millisecond) // let the async state save finish before TempDir cleanup
}
