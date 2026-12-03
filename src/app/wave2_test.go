package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFeedbackRecordAndAverage(t *testing.T) {
	_, srv, _ := extrasGW(t)
	if code, r := xpost(t, srv, "/api/feedback", `{"project":"demo","rating":5,"note":"جامد"}`); code != 200 || r["ok"] == nil {
		t.Fatalf("feedback post: %d %v", code, r)
	}
	xpost(t, srv, "/api/feedback", `{"project":"demo","rating":3}`)
	code, out := xget(t, srv, "/api/feedback?project=demo")
	if code != 200 {
		t.Fatalf("feedback get: %d", code)
	}
	raw, _ := json.Marshal(out)
	var res struct {
		Count   int     `json:"count"`
		Average float64 `json:"average"`
	}
	json.Unmarshal(raw, &res)
	if res.Count != 2 || res.Average != 4.0 {
		t.Fatalf("bad feedback aggregation: %+v", res)
	}
	// out-of-range rating refused
	if code, _ := xpost(t, srv, "/api/feedback", `{"project":"demo","rating":9}`); code == 200 {
		t.Fatal("rating 9 accepted")
	}
}

func TestPlanEstimateFromRealData(t *testing.T) {
	g, srv, _ := extrasGW(t)
	g.Mem.ImportPlan("demo", "- [ ] واحد\n- [ ] اتنين\n- [ ] تلاتة\n- [ ] اربعة")
	g.Mem.Accept("demo", 1, []string{"build"}, 0)
	// 4 requests logged -> per-item = 4/1 capped sensible
	e := logEntry{Time: g.now().Format(time.RFC3339), Requested: "auto", Result: "ok", Ms: 1, Attempts: []attemptLog{{Provider: "p", Model: "m", Status: 200}}}
	b, _ := json.Marshal(e)
	os.MkdirAll(g.P.Logs(), 0o755)
	os.WriteFile(filepath.Join(g.P.Logs(), "gateway-"+g.now().Format("2006-01-02")+".jsonl"), []byte(strings.Repeat(string(b)+"\n", 4)), 0o644)
	code, out := xget(t, srv, "/api/plan/estimate?project=demo")
	if code != 200 {
		t.Fatalf("estimate: %d %v", code, out)
	}
	if out["remaining_items"].(float64) != 3 {
		t.Fatalf("remaining: %v", out)
	}
	est := out["estimated_requests"].(float64)
	if est < 3 || est > 12 {
		t.Fatalf("estimate out of sane range: %v", est)
	}
	// project without plan
	code, out = xget(t, srv, "/api/plan/estimate?project=none")
	if out["error"] == nil {
		t.Fatal("no error for planless project")
	}
}

func TestWeeklyReportFromLogs(t *testing.T) {
	g, srv, _ := extrasGW(t)
	e := logEntry{Time: g.now().Format(time.RFC3339), Requested: "auto", Result: "ok", Ms: 1, Attempts: []attemptLog{{Provider: "p1", Model: "m", Status: 200}}}
	f := logEntry{Time: g.now().Format(time.RFC3339), Requested: "auto", Result: "error", Ms: 1, Attempts: []attemptLog{{Provider: "p1", Model: "m", Status: 429, Reason: "rate_limit"}}}
	be, _ := json.Marshal(e)
	bf, _ := json.Marshal(f)
	os.MkdirAll(g.P.Logs(), 0o755)
	os.WriteFile(filepath.Join(g.P.Logs(), "gateway-"+g.now().Format("2006-01-02")+".jsonl"), []byte(string(be)+"\n"+string(bf)+"\n"+string(bf)+"\n"), 0o644)
	code, out := xget(t, srv, "/api/report/weekly")
	if code != 200 || out["path"] == nil {
		t.Fatalf("weekly: %d %v", code, out)
	}
	if _, err := os.Stat(out["path"].(string)); err != nil {
		t.Fatalf("weekly file missing: %v", err)
	}
	content := out["content"].(string)
	if !strings.Contains(content, "ملخص الأسبوع") || !strings.Contains(content, "p1") || !strings.Contains(content, "rate_limit") {
		t.Fatalf("weekly content incomplete: %s", content[:200])
	}
}
