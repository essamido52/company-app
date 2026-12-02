package app

import (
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
	g, err := newGateway(t.TempDir())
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
	g, err := newGateway(t.TempDir())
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
	g, err := newGateway(t.TempDir())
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
