package app

// A36 part 3: a model proposes a diff per finding. A proposal is a candidate only: it is
// stored unapproved, exact by construction, bounded per round, recorded with usage, and a
// bad answer is a failed proposal on record. Nothing here applies anything.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// genProject makes a Go module with n hardcoded keys and returns the gateway, the file and the report.
func genProject(t *testing.T, n int) (*Gateway, string, auditReport, *http.ServeMux) {
	t.Helper()
	g := testGW(t)
	proj := filepath.Join(g.P.Root, "projects", "gp")
	os.MkdirAll(proj, 0o755)
	os.WriteFile(filepath.Join(proj, "go.mod"), []byte("module gp\n\ngo 1.21\n"), 0o644)
	var b strings.Builder
	b.WriteString("package gp\n\n")
	for i := 0; i < n; i++ {
		b.WriteString("var key" + string(rune('A'+i)) + " = \"sk-test" + strings.Repeat(string(rune('a'+i)), 14) + "\"\n")
	}
	file := filepath.Join(proj, "main.go")
	os.WriteFile(file, []byte(b.String()), 0o644)
	rep := g.auditRun("project:gp", proj, "test")
	g.auditSave(rep)
	mux := http.NewServeMux()
	g.registerSelfAudit(mux)
	g.registerSelfApply(mux)
	g.registerSelfGen(mux)
	return g, file, rep, mux
}

func withGen(t *testing.T, fn func(ctx context.Context, g *Gateway, msgs []Msg) (string, string, selfGenUsage, error)) {
	t.Helper()
	selfGenFn = fn
	t.Cleanup(func() { selfGenFn = nil })
}

func TestGenerateStoresAnExactUnapprovedCandidateWithUsage(t *testing.T) {
	g, file, rep, mux := genProject(t, 1)
	before, _ := os.ReadFile(file)
	var sent string
	cost := 0.0004
	withGen(t, func(ctx context.Context, g *Gateway, msgs []Msg) (string, string, selfGenUsage, error) {
		sent = msgs[1].Content
		return `{"start":3,"end":3,"new":["var keyA = \"\""],"reason":"المفتاح ماينفعش يتكتب في الكود"}`, "m-x", selfGenUsage{Prompt: 120, Completion: 30, Cost: &cost}, nil
	})
	if strings.Contains(sent, "sk-testaaaaaaaaaaaaaa") {
		t.Fatal("a key-looking value must be masked before the code goes to a model")
	}
	res, code := g.auditGenerate(rep, nil, 0)
	if code != 200 {
		t.Fatalf("%d %v", code, res)
	}
	if strings.Contains(sent, "sk-testaaaaaaaaaaaaaa") {
		t.Fatalf("the key reached the model: %s", sent)
	}
	st := g.applyLoad()
	p, ok := st.Patches[rep.Findings[0].ID]
	if !ok || p.Old[0] != `var keyA = "sk-testaaaaaaaaaaaaaa"` || p.New[0] != `var keyA = ""` {
		t.Fatalf("the old lines must come from the file itself: %+v", p)
	}
	if len(st.Approved) != 0 {
		t.Fatal("a candidate is never approved")
	}
	if now, _ := os.ReadFile(file); string(now) != string(before) {
		t.Fatal("generating must not touch the code")
	}
	rec := g.genLoad().Items[rep.Findings[0].ID]
	if rec.Status != "proposed" || rec.Usage.Prompt != 120 || rec.Usage.Completion != 30 || rec.Usage.Cost == nil || rec.Model != "m-x" || rec.Reason == "" || rec.At == "" {
		t.Fatalf("the proposal must record reason, model, usage and time: %+v", rec)
	}
	// and the candidate goes down the existing road: approve the hash, then apply with checks
	approve(t, mux, rep.Findings[0].ID)
	lg := g.auditApply(g.auditLoad())
	if lg.RolledBack || len(lg.Items) != 1 || lg.Items[0].Result != "applied" {
		t.Fatalf("an approved candidate must apply through the normal path: %+v", lg)
	}
}

func TestGenerateMarksBadAnswersAsFailedAndRemembersThem(t *testing.T) {
	g, file, rep, _ := genProject(t, 3)
	before, _ := os.ReadFile(file)
	answers := []string{
		`no json here at all`,
		`{"start":90,"end":91,"new":["x"],"reason":"r"}`,
		`{"start":3,"end":3,"new":["var keyA = \"sk-testaaaaaaaaaaaaaa\""],"reason":"same"}`,
	}
	i := 0
	calls := 0
	withGen(t, func(ctx context.Context, g *Gateway, msgs []Msg) (string, string, selfGenUsage, error) {
		calls++
		a := answers[i%len(answers)]
		i++
		return a, "m", selfGenUsage{Prompt: 10, Completion: 2}, nil
	})
	res, _ := g.auditGenerate(rep, nil, 0)
	if res["ok"] != true || calls != len(rep.Findings) {
		t.Fatalf("each finding gets one try: %v calls=%d", res, calls)
	}
	gs := g.genLoad()
	for _, f := range rep.Findings {
		r := gs.Items[f.ID]
		if r.Status != "failed" || r.Reason == "" || r.Usage.Prompt != 10 || r.Tries != 1 {
			t.Fatalf("a bad answer is a failed proposal with its reason and usage: %+v", r)
		}
	}
	if len(g.applyLoad().Patches) != 0 {
		t.Fatal("a failed proposal must store no diff")
	}
	// the next round does not spend on what was already tried
	calls = 0
	g.auditGenerate(rep, nil, 0)
	if calls != 0 {
		t.Fatalf("tried findings must not be retried on their own: %d", calls)
	}
	// an explicit pick retries and counts the try
	g.auditGenerate(rep, []string{rep.Findings[0].ID}, 0)
	if calls != 1 || g.genLoad().Items[rep.Findings[0].ID].Tries != 2 {
		t.Fatalf("an explicit pick runs again: calls=%d %+v", calls, g.genLoad().Items[rep.Findings[0].ID])
	}
	if now, _ := os.ReadFile(file); string(now) != string(before) {
		t.Fatal("generating must not touch the code")
	}
}

func TestGenerateStopsAtTheRoundLimit(t *testing.T) {
	g, _, rep, _ := genProject(t, 8)
	if len(rep.Findings) < 8 {
		t.Fatalf("need 8 findings: %d", len(rep.Findings))
	}
	calls := 0
	withGen(t, func(ctx context.Context, g *Gateway, msgs []Msg) (string, string, selfGenUsage, error) {
		calls++
		return `{"start":0,"end":0,"new":[],"reason":"no"}`, "m", selfGenUsage{}, nil
	})
	res, _ := g.auditGenerate(rep, nil, 100)
	if calls != 5 || res["left_for_next_round"] != len(rep.Findings)-5 {
		t.Fatalf("at most 5 per round whatever is asked: calls=%d %v", calls, res)
	}
	items := g.genLoad().Items
	if len(items) != 5 {
		t.Fatalf("exactly the 5 tried are recorded: %d", len(items))
	}
	for _, r := range items {
		if r.Status != "failed" || !strings.Contains(r.Reason, "مش قادر") {
			t.Fatalf("a model that says it cannot fix safely is a failed proposal: %+v", r)
		}
	}
}

func TestGenerateSaysWhenNoProviderCanAnswer(t *testing.T) {
	g, _, rep, mux := genProject(t, 2) // the test gateway has no provider and no account
	res, code := g.auditGenerate(rep, nil, 0)
	if code != 200 || res["no_provider"] != true || !strings.Contains(res["note"].(string), "مفيش مزود متاح لتوليد إصلاح") {
		t.Fatalf("with no provider it must say so: %d %v", code, res)
	}
	if len(g.genLoad().Items) != 0 {
		t.Fatal("nothing was tried, so nothing is marked")
	}
	// a provider that is down mid-round leaves the rest untried
	withGen(t, func(ctx context.Context, g *Gateway, msgs []Msg) (string, string, selfGenUsage, error) {
		return "", "", selfGenUsage{}, errNoModels
	})
	res, _ = g.auditGenerate(rep, nil, 0)
	if res["no_provider"] != true || len(g.genLoad().Items) != 0 {
		t.Fatalf("a provider that is down is not the finding's fault: %v", res)
	}
	// endpoint: bad id refused, GET refused
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/selfaudit/generate", nil))
	if w.Code != 405 {
		t.Fatalf("generate is POST only: %d", w.Code)
	}
	if w := auditPost(mux, "/api/selfaudit/generate", map[string]any{"ids": []string{"zz"}}); w.Code != 400 {
		t.Fatalf("bad id: %d", w.Code)
	}
	w = auditPost(mux, "/api/selfaudit/generate", map[string]any{})
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != 200 || out["ok"] != true {
		t.Fatalf("the endpoint must run a round: %d %s", w.Code, w.Body.String())
	}
}
