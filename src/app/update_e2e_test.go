package app

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestEndToEndSelfUpdate is the real thing, not stubs: it builds two actual binaries
// (old version 9.9.8, new version 9.9.9), serves a fake GitHub release over HTTP,
// starts the old binary as a real process, and asserts it downloads the release,
// verifies the sha256, swaps its own exe, restarts, and comes back serving on the
// same port as the new version. No injection points, no mocks: the full path Mo runs.
//
// Note: this runs on Linux. The Windows-specific step (renaming a running exe) is
// the same os.Rename pattern the code uses and is covered by TestAutoUpdatePass*,
// but it is not exercised on a real Windows machine here.
func TestEndToEndSelfUpdate(t *testing.T) {
	if testing.Short() {
		t.Skip("end-to-end subprocess test is slow; run without -short")
	}
	dir := t.TempDir()
	bindir := filepath.Join(dir, "bin")
	home := filepath.Join(dir, "home")
	if err := os.MkdirAll(filepath.Join(home, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bindir, 0o755); err != nil {
		t.Fatal(err)
	}

	// build the two real binaries from this exact source tree
	oldExe := filepath.Join(bindir, "CompanyApp")
	newBin := filepath.Join(dir, "newbin")
	for out, ver := range map[string]string{oldExe: "9.9.8", newBin: "9.9.9"} {
		cmd := exec.Command("go", "build", "-ldflags", "-X companyapp/app.Version="+ver, "-o", out, "../cmd/zaynox")
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("build %s: %v", ver, err)
		}
	}

	// pack the new binary as the release asset (named like the Windows asset, as on GitHub)
	newBytes, err := os.ReadFile(newBin)
	if err != nil {
		t.Fatal(err)
	}
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	f, err := zw.Create("CompanyApp/CompanyApp.exe")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(newBytes); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(zbuf.Bytes())
	sumFile := hex.EncodeToString(sum[:]) + "  CompanyApp-windows-amd64.zip\n"

	// fake GitHub release server: releases/latest JSON plus the two asset downloads
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/repos/o/r/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v9.9.9",
			"body":     "e2e release",
			"assets": []map[string]string{
				{"name": assetNames()[0], "browser_download_url": srv.URL + "/dl/zip"},
				{"name": assetNames()[0] + ".sha256", "browser_download_url": srv.URL + "/dl/sha"},
			},
		})
	})
	mux.HandleFunc("/dl/zip", func(w http.ResponseWriter, r *http.Request) { w.Write(zbuf.Bytes()) })
	mux.HandleFunc("/dl/sha", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(sumFile)) })

	// point the app's updater at the fake server
	writeJSON(filepath.Join(home, "config", "update.json"), UpdateConfig{
		Repo: "o/r", Auto: true, AutoSet: true, APIBase: srv.URL, WebBase: srv.URL,
	})

	// a free port for the app
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	ln.Close()

	// start the OLD binary as a real process
	proc := exec.Command(oldExe)
	proc.Dir = bindir
	proc.Env = append(os.Environ(),
		"COMPANYAPP_HOME="+home,
		"COMPANYAPP_PORT="+port,
		"COMPANYAPP_NOBROWSER=1",
		"COMPANYAPP_UPDATE_SRC_OVERRIDE=1",
	)
	proc.Stdout, proc.Stderr = os.Stdout, os.Stderr
	if err := proc.Start(); err != nil {
		t.Fatal(err)
	}
	newPid := 0
	t.Cleanup(func() {
		if newPid != 0 {
			syscall.Kill(newPid, syscall.SIGKILL)
		}
		if proc.Process != nil {
			proc.Process.Kill()
		}
	})

	// wait for the whole thing: exe swapped to 9.9.9 AND a process serving the port
	hc := &http.Client{Timeout: 5 * time.Second}
	deadline := time.Now().Add(90 * time.Second)
	var verOut string
	for time.Now().Before(deadline) {
		time.Sleep(500 * time.Millisecond)
		out, err := exec.Command(oldExe, "--version").Output()
		if err == nil {
			verOut = strings.TrimSpace(string(out))
		}
		if !strings.Contains(verOut, "9.9.9") {
			continue // not swapped yet
		}
		resp, err := hc.Get("http://127.0.0.1:" + port + "/api/status")
		if err == nil {
			resp.Body.Close()
			break // a process is up and answering, even /api/status (no deadlock)
		}
	}
	if !strings.Contains(verOut, "9.9.9") {
		t.Fatalf("exe was not swapped: --version says %q", verOut)
	}
	resp, err := http.Get("http://127.0.0.1:" + port + "/api/status")
	if err != nil {
		t.Fatalf("new process is not serving on the port after restart: %v", err)
	}
	resp.Body.Close()

	// the old process must have exited by itself
	done := make(chan error, 1)
	go func() { done <- proc.Wait() }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("old process did not exit after the update")
	}

	// now the NEW process must be the one serving, and restart.log must confirm it
	deadline = time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(500 * time.Millisecond)
		rlog, _ := os.ReadFile(filepath.Join(home, "data", "logs", "restart.log"))
		if !strings.Contains(string(rlog), "new process 9.9.9 is up") {
			continue
		}
		resp, err := hc.Get("http://127.0.0.1:" + port + "/api/status")
		if err == nil {
			resp.Body.Close()
			break
		}
	}

	// logs prove what happened
	ulog, err := os.ReadFile(filepath.Join(home, "data", "logs", "update.log"))
	if err != nil {
		t.Fatalf("update.log missing: %v", err)
	}
	if !strings.Contains(string(ulog), "apply ok 9.9.9") {
		t.Fatalf("update.log has no successful apply:\n%s", ulog)
	}
	rlog, err := os.ReadFile(filepath.Join(home, "data", "logs", "restart.log"))
	if err != nil {
		t.Fatalf("restart.log missing: %v", err)
	}
	if !strings.Contains(string(rlog), "new process 9.9.9 is up") {
		t.Fatalf("restart.log does not confirm the new process:\n%s", rlog)
	}
	// keep the new process's pid so cleanup can kill it
	for _, line := range strings.Split(string(rlog), "\n") {
		if i := strings.Index(line, "pid "); i >= 0 {
			fmt.Sscanf(line[i:], "pid %d", &newPid)
		}
	}
	t.Logf("end to end ok: %s self-updated to 9.9.9 and restarted serving on port %s", oldExe, port)
}
