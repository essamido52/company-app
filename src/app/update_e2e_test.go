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
	runSelfUpdateE2E(t, "9.9.8", "9.9.9", false)
}

// TestEndToEndSelfUpdateReleaseShape runs the same real-process path with the exact shape the
// published releases have: the installed build is 0.12.4 (what Mo runs), the release is the
// stable v0.12.5 tag with a BARE hex .sha256 (what we upload), and a newer pre-release sits in
// the releases list that the installed updater must ignore (/releases/latest never returns it).
func TestEndToEndSelfUpdateReleaseShape(t *testing.T) {
	runSelfUpdateE2E(t, "0.12.4", "0.12.5", true)
}

func runSelfUpdateE2E(t *testing.T, oldVer, newVer string, releaseShape bool) {
	if testing.Short() {
		t.Skip("ENV-SKIP: end-to-end subprocess test is slow; run without -short")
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
	oldExe := filepath.Join(bindir, exeName("CompanyApp"))
	newBin := filepath.Join(dir, "newbin")
	for out, ver := range map[string]string{oldExe: oldVer, newBin: newVer} {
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
	if releaseShape {
		sumFile = hex.EncodeToString(sum[:]) + "\n" // the per-ZIP .sha256 we publish: bare digest + newline
	}

	// fake GitHub release server: releases/latest JSON plus the two asset downloads
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/repos/o/r/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v" + newVer,
			"body":     "e2e release",
			"assets": []map[string]string{
				{"name": assetNames()[0], "browser_download_url": srv.URL + "/dl/zip"},
				{"name": assetNames()[0] + ".sha256", "browser_download_url": srv.URL + "/dl/sha"},
			},
		})
	})
	// a pre-release newer than the stable one: GitHub's /releases/latest never serves it, and
	// the installed updater must not go looking for it elsewhere
	mux.HandleFunc("/repos/o/r/releases", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode([]map[string]any{{"tag_name": "v99.0.0", "prerelease": true, "assets": []map[string]string{}}})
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
	_, exited := startTestProcess(t, oldExe, bindir, append(os.Environ(),
		"COMPANYAPP_HOME="+home,
		"COMPANYAPP_PORT="+port,
		"COMPANYAPP_NOBROWSER=1",
		"COMPANYAPP_UPDATE_SRC_OVERRIDE=1",
	), func(c *exec.Cmd) { c.Stdout, c.Stderr = os.Stdout, os.Stderr })
	newPid := 0
	t.Cleanup(func() { killPID(newPid) })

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
		if !strings.Contains(verOut, newVer) {
			continue // not swapped yet
		}
		break // swapped. An answer on the port now may still be the OLD process shutting down, so it proves nothing: the NEW process is checked below, after the old one has exited
	}
	if !strings.Contains(verOut, newVer) {
		t.Fatalf("exe was not swapped: --version says %q", verOut)
	}

	// the old process must have exited by itself
	select {
	case <-exited:
	case <-time.After(10 * time.Second):
		t.Fatal("old process did not exit after the update")
	}

	// now the NEW process must be the one serving, and restart.log must confirm it
	deadline = time.Now().Add(30 * time.Second)
	served := false
	for time.Now().Before(deadline) {
		time.Sleep(500 * time.Millisecond)
		rlog, _ := os.ReadFile(filepath.Join(home, "data", "logs", "restart.log"))
		if !strings.Contains(string(rlog), "new process "+newVer+" is up") {
			continue
		}
		resp, err := hc.Get("http://127.0.0.1:" + port + "/api/status")
		if err == nil {
			resp.Body.Close()
			served = true
			break
		}
	}
	if !served {
		t.Fatal("the new process logged that it is up but never answered on the port (listener bound before it logged, so this is a real failure)")
	}

	// logs prove what happened
	ulog, err := os.ReadFile(filepath.Join(home, "data", "logs", "update.log"))
	if err != nil {
		t.Fatalf("update.log missing: %v", err)
	}
	if !strings.Contains(string(ulog), "apply ok "+newVer) {
		t.Fatalf("update.log has no successful apply:\n%s", ulog)
	}
	rlog, err := os.ReadFile(filepath.Join(home, "data", "logs", "restart.log"))
	if err != nil {
		t.Fatalf("restart.log missing: %v", err)
	}
	if !strings.Contains(string(rlog), "new process "+newVer+" is up") {
		t.Fatalf("restart.log does not confirm the new process:\n%s", rlog)
	}
	// keep the new process's pid so cleanup can kill it
	for _, line := range strings.Split(string(rlog), "\n") {
		if i := strings.Index(line, "pid "); i >= 0 {
			fmt.Sscanf(line[i:], "pid %d", &newPid)
		}
	}
	// the version endpoint of the running new process reports the new version
	if resp, err := hc.Get("http://127.0.0.1:" + port + "/api/version"); err != nil {
		t.Fatalf("version endpoint: %v", err)
	} else {
		var vb map[string]string
		json.NewDecoder(resp.Body).Decode(&vb)
		resp.Body.Close()
		if vb["version"] != newVer {
			t.Fatalf("/api/version after the update says %v, want %s", vb, newVer)
		}
	}
	t.Logf("end to end ok: %s self-updated %s -> %s and restarted serving on port %s", oldExe, oldVer, newVer, port)
}
