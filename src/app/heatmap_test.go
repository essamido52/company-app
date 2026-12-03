package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStreamCHeatmapFromLogs(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 3, 15, 0, 0, 0, time.UTC)
	mk := func(ts, result, prov string) string {
		return fmt.Sprintf(`{"time":%q,"requested":"auto","result":%q,"ms":10,"attempts":[{"provider":%q,"account":"a","model":"m","status":200}]}`, ts, result, prov)
	}
	body := mk("2026-12-03T14:10:00Z", "ok", "groq") + "\n" +
		mk("2026-12-03T14:20:00Z", "ok", "groq") + "\n" +
		mk("2026-12-03T14:30:00Z", "fail", "groq") + "\n" +
		mk("2026-12-03T14:40:00Z", "ok", "groq") + "\n" +
		mk("2026-12-03T09:00:00Z", "ok", "openrouter") + "\n" +
		mk("2026-11-01T09:00:00Z", "ok", "old") + "\n" // outside the window
	if err := os.WriteFile(filepath.Join(dir, "gateway-2026-12-03.jsonl"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	rows := scHeatmap(dir, now)
	if len(rows) != 2 {
		t.Fatalf("rows = %d: %+v", len(rows), rows)
	}
	if rows[0].Provider != "groq" || rows[0].Total != 4 || rows[0].Failures != 1 {
		t.Fatalf("first row = %+v", rows[0])
	}
	last := rows[0].Cells[23]
	if last.OK != 3 || last.Fail != 1 {
		t.Fatalf("current hour cell = %+v", last)
	}
	if last.Level != 2 {
		t.Fatalf("level = %d, want 2 (one failure in four)", last.Level)
	}
}

func TestStreamCHeatLevel(t *testing.T) {
	if scHeatLevel(0, 0) != 0 {
		t.Fatal("no traffic should be level 0")
	}
	if scHeatLevel(5, 0) != 4 {
		t.Fatal("all good should be level 4")
	}
	if scHeatLevel(1, 9) != 1 {
		t.Fatal("mostly failing should be level 1")
	}
	if scHeatLevel(9, 1) != 3 {
		t.Fatal("one failure in ten should be level 3")
	}
}

func TestStreamCHeatmapEmpty(t *testing.T) {
	g := testGW(t)
	code, out := scGet(t, g, "/api/health/heatmap")
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	if out["hint"] == nil {
		t.Fatal("empty heatmap should carry a neutral hint")
	}
}
