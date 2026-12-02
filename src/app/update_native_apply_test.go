package app

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// staging extracts the bundle zip, strips the top folder, and writes a swap script
// that moves the new bundle in place and keeps the old one as .prev.
func TestStageNativeUpdate(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("Zaynox/_internal/zaynox-backend.exe")
	w.Write([]byte("new-backend-binary"))
	w2, _ := zw.Create("Zaynox/Zaynox.exe")
	w2.Write([]byte("new-shell"))
	zw.Close()

	dir := t.TempDir()
	binDir := filepath.Join(dir, "Zaynox", "_internal")
	os.MkdirAll(binDir, 0o755)
	exe := filepath.Join(binDir, "zaynox-backend.exe")
	os.WriteFile(exe, []byte("old"), 0o755)

	script, err := stageNativeUpdate(buf.Bytes(), exe, "native-win-8")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "Zaynox.new", "_internal", "zaynox-backend.exe")); err != nil {
		t.Fatal("staged backend exe missing:", err)
	}
	b, _ := os.ReadFile(script)
	s := string(b)
	for _, want := range []string{"Zaynox.prev", "Zaynox.new", "taskkill", "start"} {
		if !bytes.Contains(b, []byte(want)) {
			t.Fatalf("swap script missing %q:\n%s", want, s)
		}
	}
	// a zip without the backend exe must be refused
	var bad bytes.Buffer
	zb := zip.NewWriter(&bad)
	w3, _ := zb.Create("Zaynox/readme.txt")
	w3.Write([]byte("x"))
	zb.Close()
	if _, err := stageNativeUpdate(bad.Bytes(), exe, "native-win-8"); err == nil {
		t.Fatal("bundle missing the backend exe must be refused")
	}
}

// the native pass applies through ApplyUpdateNative (which spawns the swapper and exits).
func TestAutoUpdatePassNativeApplies(t *testing.T) {
	old := NativeUI
	NativeUI = "1"
	defer func() { NativeUI = old }()
	g, err := newGateway(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	called := false
	oldSpawn, oldExit := spawnDetachedFn, exitFn
	spawnDetachedFn = func(string) error { called = true; return nil }
	exitFn = func(int) {}
	defer func() { spawnDetachedFn, exitFn = oldSpawn, oldExit }()
	// stageNativeUpdate runs inside ApplyUpdateNative; point exePath at a temp bundle
	binDir := filepath.Join(g.P.Root, "Zaynox", "_internal")
	os.MkdirAll(binDir, 0o755)
	os.WriteFile(filepath.Join(binDir, "zaynox-backend.exe"), []byte("old"), 0o755)
	oldExe := exePathFn
	exePathFn = func() (string, error) { return filepath.Join(binDir, "zaynox-backend.exe"), nil }
	defer func() { exePathFn = oldExe }()
	// fake update server: zip + sha256
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	w4, _ := zw.Create("Zaynox/_internal/zaynox-backend.exe")
	w4.Write([]byte("new"))
	zw.Close()
	h := sha256.Sum256(zbuf.Bytes())
	sum := hex.EncodeToString(h[:])
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if bytes.HasSuffix([]byte(r.URL.Path), []byte(".sha256")) {
			w.Write([]byte(sum))
			return
		}
		w.Write(zbuf.Bytes())
	}))
	defer srv.Close()
	info := UpdateInfo{Latest: "native-win-9", Available: true, zipURL: srv.URL + "/z.zip", sumURL: srv.URL + "/z.sha256"}
	if err := g.ApplyUpdateNative(info, filepath.Join(binDir, "zaynox-backend.exe")); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("swapper was not spawned")
	}
}
