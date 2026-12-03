package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStreamCUsageHistoryFromLogs(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	body := `{"time":"2026-12-03T09:00:00Z","requested":"auto","result":"ok","ms":100,"attempts":[{"provider":"groq","account":"a","model":"m","status":200}]}
{"time":"2026-12-03T09:05:00Z","requested":"auto","result":"ok","ms":300,"attempts":[{"provider":"groq","account":"a","model":"m","status":200}]}
{"time":"2026-12-03T10:00:00Z","requested":"auto","result":"fail","ms":50,"attempts":[{"provider":"openrouter","account":"b","model":"m","status":429}]}
`
	if err := os.WriteFile(filepath.Join(dir, "gateway-2026-12-03.jsonl"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	rows := scUsageHistory(dir, now, 7)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	d := rows[0]
	if d.Requests != 3 || d.Failures != 1 {
		t.Fatalf("day = %+v", d)
	}
	if d.Providers["groq"] != 2 || d.Providers["openrouter"] != 1 {
		t.Fatalf("providers = %v", d.Providers)
	}
	if d.AvgMs != 150 {
		t.Fatalf("avg = %d, want 150", d.AvgMs)
	}
	weeks := scUsageByWeek(rows)
	if len(weeks) != 1 || weeks[0].Requests != 3 {
		t.Fatalf("weeks = %+v", weeks)
	}
	if weeks[0].Week != scISOWeek(now) {
		t.Fatalf("week label = %q", weeks[0].Week)
	}
}

func TestStreamCUsageHistoryEmpty(t *testing.T) {
	g := testGW(t)
	code, out := scGet(t, g, "/api/usage/history?days=7")
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	if out["total_requests"] != float64(0) {
		t.Fatalf("total = %v", out["total_requests"])
	}
	if out["hint"] == nil {
		t.Fatal("empty history should carry a neutral hint")
	}
}
