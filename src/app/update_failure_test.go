package app

// The update path must survive every failure the owner can hit, leave the app running, and
// say plainly what happened and what happens next. One test per failure mode.

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testBundle(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("Zaynox/_internal/zaynox-backend.exe")
	w.Write([]byte("new backend"))
	w2, _ := zw.Create("Zaynox/Zaynox.exe")
	w2.Write([]byte("shell"))
	zw.Close()
	return buf.Bytes()
}

// A checksum that does not match the downloaded zip must stop the install, not warn.
func TestFailureModeWrongChecksumIsRefused(t *testing.T) {
	zb := testBundle(t)
	wrong := sha256.Sum256([]byte("something else"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".sha256") {
			w.Write([]byte(hex.EncodeToString(wrong[:])))
			return
		}
		w.Write(zb)
	}))
	defer srv.Close()
	info := UpdateInfo{Latest: "native-win-9", zipURL: srv.URL + "/z.zip", sumURL: srv.URL + "/z.zip.sha256"}
	if _, err := downloadVerifiedZip(info); err == nil || !strings.Contains(err.Error(), "البصمة") {
		t.Fatalf("a wrong checksum must be refused, got %v", err)
	}
}

// A truncated zip must leave nothing behind that a later start could install.
func TestFailureModeTruncatedZipLeavesNothingStaged(t *testing.T) {
	dir := t.TempDir()
	binDir := filepath.Join(dir, "Zaynox", "_internal")
	os.MkdirAll(binDir, 0o755)
	exe := filepath.Join(binDir, "zaynox-backend.exe")
	os.WriteFile(exe, []byte("old"), 0o755)
	zb := testBundle(t)
	if _, err := stageNativeUpdate(zb[:len(zb)/2], exe, "native-win-9"); err == nil {
		t.Fatal("a truncated zip must not stage")
	}
	if _, err := os.Stat(filepath.Join(dir, "Zaynox.new")); err == nil {
		t.Fatal("a failed stage must not leave a .new folder")
	}
	if b, err := os.ReadFile(exe); err != nil || string(b) != "old" {
		t.Fatal("the running install must be untouched")
	}
}

// Spaces and Arabic in the install path are normal on a Windows machine.
func TestFailureModeInstallPathWithSpacesAndArabic(t *testing.T) {
	dir := t.TempDir()
	install := filepath.Join(dir, "مساحة فارغة", "Zaynox")
	binDir := filepath.Join(install, "_internal")
	os.MkdirAll(binDir, 0o755)
	exe := filepath.Join(binDir, "zaynox-backend.exe")
	os.WriteFile(exe, []byte("old"), 0o755)
	if _, err := stageNativeUpdate(testBundle(t), exe, "native-win-9"); err != nil {
		t.Fatalf("a path with spaces and Arabic must work: %v", err)
	}
	if _, err := os.Stat(filepath.Join(install+".new", "_internal", "zaynox-backend.exe")); err != nil {
		t.Fatalf("the bundle was not staged: %v", err)
	}
}

// No write permission next to the install: a plain error, the app keeps running.
func TestFailureModeUnwritableInstallDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		// chmod 0555 does not stop file creation on Windows, so this would pass there for
		// the wrong reason. The Windows case (an ACL deny, antivirus) cannot be simulated in
		// CI; what the Windows leg does prove is the message itself, through
		// TestFailureModeDiskFullIsPlain, which checks the classifier both platforms use.
		t.Skip("ENV-SKIP: a read-only directory is a POSIX permission model: the Windows equivalent (ACL deny) is not reproducible in CI")
	}
	if os.Geteuid() == 0 {
		t.Skip("ENV-SKIP: root ignores directory permissions")
	}
	dir := t.TempDir()
	install := filepath.Join(dir, "Zaynox")
	os.MkdirAll(filepath.Join(install, "_internal"), 0o755)
	exe := filepath.Join(install, "_internal", "zaynox-backend.exe")
	os.WriteFile(exe, []byte("old"), 0o755)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	_, err := stageNativeUpdate(testBundle(t), exe, "native-win-9")
	if err == nil {
		t.Fatal("a read-only install folder must fail loudly")
	}
	if !strings.Contains(err.Error(), "مقدرتش") && !strings.Contains(err.Error(), "فشل") {
		t.Fatalf("the error must be plain and in Arabic: %v", err)
	}
}

// Two checks at the same instant must make one request each, not one per caller: the feed
// poll and the API call are counted separately because the feed is free and the API is not.
func TestFailureModeConcurrentChecksMakeOneRequest(t *testing.T) {
	var hits, apiHits, feedHits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		if strings.HasSuffix(r.URL.Path, "/releases.atom") {
			atomic.AddInt32(&feedHits, 1)
		} else {
			atomic.AddInt32(&apiHits, 1)
		}
		time.Sleep(50 * time.Millisecond)
		w.Header().Set("ETag", `"v1"`)
		w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old := NativeUI
	NativeUI = "1"
	defer func() { NativeUI = old }()
	cfg := UpdateConfig{APIBase: srv.URL, WebBase: srv.URL, Repo: "o/r"}
	g.saveUpdateCfg(cfg)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			g.checkUpdateNetNative(cfg, UpdateInfo{Current: "native-win-3"})
		}()
	}
	wg.Wait()
	if n := atomic.LoadInt32(&apiHits); n > 1 {
		t.Fatalf("8 concurrent checks made %d API request(s)", n)
	}
	if n := atomic.LoadInt32(&feedHits); n > 1 {
		t.Fatalf("8 concurrent checks made %d feed request(s)", n)
	}
	if n := atomic.LoadInt32(&hits); n == 0 {
		t.Fatal("no request was made at all")
	}
}
