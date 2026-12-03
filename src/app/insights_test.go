package app

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Insights: repeated errors propose rules, degrading providers get flagged,
// per-model real-run stats come from the actual logs.
func TestInsightsFromRealLogs(t *testing.T) {
	g, err := newGateway(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(g.P.Logs(), 0o755)
	now := g.now()
	mk := func(ts time.Time, result string, at ...attemptLog) string {
		e := logEntry{Time: ts.Format(time.RFC3339), Requested: "auto", Result: result, Ms: 5, Attempts: at}
		b, _ := json.Marshal(e)
		return string(b)
	}
	var lines []string
	// same provider, same reason, 3 times in 24h -> rule proposal
	for i := 0; i < 3; i++ {
		lines = append(lines, mk(now.Add(-2*time.Hour), "error", attemptLog{Provider: "badprov", Account: "k", Model: "m1", Status: 429, Reason: "rate_limit"}))
	}
	// degradation: 5 of 6 recent requests fail on prov2, earlier window clean
	for i := 0; i < 5; i++ {
		lines = append(lines, mk(now.Add(-1*time.Hour), "error", attemptLog{Provider: "prov2", Account: "k", Model: "m2", Status: 500, Reason: "server_error"}))
	}
	lines = append(lines, mk(now.Add(-30*time.Minute), "ok", attemptLog{Provider: "prov2", Account: "k", Model: "m2", Status: 200}))
	for i := 0; i < 6; i++ {
		lines = append(lines, mk(now.Add(-12*time.Hour), "ok", attemptLog{Provider: "prov2", Account: "k", Model: "m2", Status: 200}))
	}
	// a healthy model for the stats table
	lines = append(lines, mk(now.Add(-1*time.Hour), "ok", attemptLog{Provider: "good", Account: "k", Model: "m9", Status: 200}))
	day := now.Format("2006-01-02")
	if err := os.WriteFile(filepath.Join(g.P.Logs(), "gateway-"+day+".jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(g.Handler())
	defer srv.Close()
	code, out := xget(t, srv, "/api/insights")
	if code != 200 {
		t.Fatalf("insights: %d %v", code, out)
	}
	raw, _ := json.Marshal(out)
	var res insightsOut
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	foundRule := false
	for _, p := range res.RuleProposals {
		if p.Provider == "badprov" && p.Reason == "rate_limit" && p.Count == 3 {
			foundRule = true
		}
	}
	if !foundRule {
		t.Fatalf("no rule proposal for repeated rate_limit: %+v", res.RuleProposals)
	}
	foundDeg := false
	for _, d := range res.Degradation {
		if d.Provider == "prov2" && d.RecentFail >= 0.8 && d.BeforeFail == 0 {
			foundDeg = true
		}
	}
	if !foundDeg {
		t.Fatalf("no degradation flag for prov2: %+v", res.Degradation)
	}
	foundModel := false
	for _, m := range res.Models {
		if m.Provider == "good" && m.Model == "m9" && m.OK == 1 && m.Fail == 0 {
			foundModel = true
		}
	}
	if !foundModel {
		t.Fatalf("model stats missing: %+v", res.Models)
	}
}
