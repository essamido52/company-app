package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func watchFixture(t *testing.T) (dir, exe, data string) {
	dir = t.TempDir()
	exe = filepath.Join(dir, "CompanyApp")
	data = filepath.Join(dir, "data")
	os.MkdirAll(filepath.Join(data, "logs"), 0o755)
	os.WriteFile(exe, []byte("NEW-BROKEN"), 0o755)
	os.WriteFile(prevPath(exe), []byte("OLD-GOOD"), 0o755)
	return
}

// A new version that never answers must be rolled back, restarted, and blacklisted.
func TestWatchdogRollsBackWhenNewVersionNeverStarts(t *testing.T) {
	_, exe, data := watchFixture(t)
	var started string
	old := startFn
	startFn = func(e string) error { started = e; return nil }
	defer func() { startFn = old }()
	if runWatch("127.0.0.1:1", "9.9.9", exe, data, 2*time.Second) {
		t.Fatal("must report failure")
	}
	b, _ := os.ReadFile(exe)
	if string(b) != "OLD-GOOD" {
		t.Fatalf("exe not rolled back: %s", b)
	}
	if started != exe {
		t.Fatal("the previous version must be started again")
	}
	if bad, _ := os.ReadFile(badVersionPath(data)); strings.TrimSpace(string(bad)) != "9.9.9" {
		t.Fatal("bad version must be recorded so the updater does not loop")
	}
	g := testGW(t)
	os.WriteFile(badVersionPath(g.P.Data()), []byte("9.9.9"), 0o644)
	if !g.isBadVersion("9.9.9") || g.isBadVersion("9.9.10") {
		t.Fatal("blacklist must match exactly that version only")
	}
}

// A healthy new version is left alone.
func TestWatchdogLeavesHealthyVersion(t *testing.T) {
	_, exe, data := watchFixture(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"version":"9.9.9"}`))
	}))
	defer srv.Close()
	if !runWatch(strings.TrimPrefix(srv.URL, "http://"), "9.9.9", exe, data, 5*time.Second) {
		t.Fatal("healthy version must pass")
	}
	if b, _ := os.ReadFile(exe); string(b) != "NEW-BROKEN" {
		t.Fatal("a healthy exe must not be swapped")
	}
}
