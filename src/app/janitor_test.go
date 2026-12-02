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

// TestCleanupPassRemovesOnlyTemp locks the janitor's boundaries: stale .new downloads and
// old bench temp dirs go; the rollback backup, projects and error/lesson files stay.
func TestCleanupPassRemovesOnlyTemp(t *testing.T) {
	g := testGW(t)
	exe := filepath.Join(g.P.Root, "CompanyApp")
	os.WriteFile(exe, []byte("x"), 0o755)
	old := exePathFn
	exePathFn = func() (string, error) { return exe, nil }
	defer func() { exePathFn = old }()

	stale := exe + ".new"
	os.WriteFile(stale, []byte("partial download"), 0o644)
	os.Chtimes(stale, time.Now().Add(-2*time.Hour), time.Now().Add(-2*time.Hour))
	backup := strings.TrimSuffix(exe, filepath.Ext(exe)) + ".prev" + filepath.Ext(exe)
	os.WriteFile(backup, []byte("rollback backup"), 0o644)
	benchDir := filepath.Join(os.TempDir(), "bench-old-test")
	os.MkdirAll(benchDir, 0o755)
	os.Chtimes(benchDir, time.Now().Add(-48*time.Hour), time.Now().Add(-48*time.Hour))
	lesson := filepath.Join(g.P.Data(), "lessons.json")
	os.WriteFile(lesson, []byte("{}"), 0o644)

	res := g.cleanupPass()
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("stale .new download must be removed")
	}
	if _, err := os.Stat(benchDir); !os.IsNotExist(err) {
		t.Fatal("old bench temp dir must be removed")
	}
	if _, err := os.Stat(backup); err != nil {
		t.Fatal("the rollback backup must never be touched")
	}
	if _, err := os.Stat(lesson); err != nil {
		t.Fatal("lesson files must never be touched")
	}
	if res.Files == 0 || res.Bytes == 0 {
		t.Fatal("the pass must count what it removed")
	}
	g.mu.Lock()
	shown := g.lastCleanup
	g.mu.Unlock()
	if shown.Files != res.Files {
		t.Fatal("the ops card reads the stored result")
	}
}

// TestDiagReportRedactsAndBundles: the report has every section and no key-shaped string.
func TestDiagReportRedactsAndBundles(t *testing.T) {
	g := testGW(t)
	g.updateLog("apply ok 0.7.5 with key sk-test123456789abcdef inside")
	srv := httptest.NewServer(g.Handler())
	defer srv.Close()
	resp, err := srv.Client().Get(srv.URL + "/api/diag")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, "attachment") {
		t.Fatal("the report must download as a file")
	}
	var rep map[string]any
	json.NewDecoder(resp.Body).Decode(&rep)
	for _, k := range []string{"version", "status", "env", "tools", "ops", "update", "update_log", "restart_log"} {
		if _, ok := rep[k]; !ok {
			t.Fatalf("missing section %s", k)
		}
	}
	for _, k := range []string{"status", "env", "tools", "ops", "update"} {
		if rep[k] == nil {
			t.Fatalf("section %s is null: it must carry data or an explicit error", k)
		}
		if m, ok := rep[k].(map[string]any); ok && m["error"] != nil {
			t.Fatalf("section %s failed to load inside the report: %v", k, m["error"])
		}
	}
	if st, ok := rep["status"].(map[string]any); !ok || st["providers"] == nil {
		t.Fatalf("status section has no real data: %v", rep["status"])
	}
	raw, _ := json.Marshal(rep)
	if strings.Contains(string(raw), "sk-test123456789abcdef") {
		t.Fatal("a key-shaped string reached the report")
	}
}

// TestBusyForUpdateIgnoresStuckRuns: a run frozen for 6h+ must not block updates.
func TestBusyForUpdateIgnoresStuckRuns(t *testing.T) {
	e := &Engine{runs: map[string]*Run{}}
	stuck := &Run{}
	stuck.st.Status = "running"
	stuck.lastMove = time.Now().Add(-7 * time.Hour)
	fresh := &Run{}
	fresh.st.Status = "running"
	fresh.lastMove = time.Now()
	e.runs["stuck"] = stuck
	if e.BusyForUpdate() {
		t.Fatal("a run stuck for 7h must not block updates")
	}
	e.runs["fresh"] = fresh
	if !e.BusyForUpdate() {
		t.Fatal("a run actually moving must block updates")
	}
}

// Finished/abandoned demo projects move to data/archive; real projects stay.
func TestCleanupArchivesOldSelfTestProjects(t *testing.T) {
	g := testGW(t)
	mk := func(name string, age time.Duration) string {
		d := filepath.Join(g.P.Root, "projects", name)
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, "SPEC.md"), []byte("x"), 0o644)
		os.Chtimes(d, time.Now().Add(-age), time.Now().Add(-age))
		return d
	}
	oldDemo := mk("selftest-20250101-000000", 3*time.Hour)
	freshDemo := mk("selftest-20991231-000000", time.Minute)
	real := mk("my-real-app", 72*time.Hour)
	g.cleanupPass()
	if _, err := os.Stat(oldDemo); !os.IsNotExist(err) {
		t.Fatal("old demo must leave projects/")
	}
	if _, err := os.Stat(filepath.Join(g.P.Data(), "archive", "selftest-20250101-000000", "SPEC.md")); err != nil {
		t.Fatal("old demo must be archived, not deleted")
	}
	if _, err := os.Stat(freshDemo); err != nil {
		t.Fatal("a fresh demo must stay")
	}
	if _, err := os.Stat(real); err != nil {
		t.Fatal("a real project must never move")
	}
}
