package app

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestEndToEndBadUpdateRollsBack: real processes. The "new" release passes the --version
// check but crashes on a normal start. The previous version must come back by itself and
// serve on the port, the bad version must be recorded, and it must not be reinstalled.
func TestEndToEndBadUpdateRollsBack(t *testing.T) {
	if testing.Short() {
		t.Skip("slow subprocess test")
	}
	dir := t.TempDir()
	bindir, home := filepath.Join(dir, "bin"), filepath.Join(dir, "home")
	os.MkdirAll(filepath.Join(home, "config"), 0o755)
	os.MkdirAll(bindir, 0o755)
	oldExe := filepath.Join(bindir, exeName("CompanyApp"))
	if out, err := exec.Command("go", "build", "-ldflags", "-X companyapp/app.Version=9.9.8", "-o", oldExe, "../cmd/zaynox").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	bad := filepath.Join(dir, "bad")
	os.MkdirAll(bad, 0o755)
	os.WriteFile(filepath.Join(bad, "go.mod"), []byte("module bad\n\ngo 1.21\n"), 0o644)
	os.WriteFile(filepath.Join(bad, "main.go"), []byte(`package main
import ("fmt";"os")
func main(){ if len(os.Args)>1 && os.Args[1]=="--version" {fmt.Println("CompanyApp 9.9.9");return}; os.Exit(1) }
`), 0o644)
	badBin := filepath.Join(dir, exeName("badbin"))
	c := exec.Command("go", "build", "-o", badBin, ".")
	c.Dir = bad
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("build bad: %v %s", err, out)
	}
	bb, _ := os.ReadFile(badBin)
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	f, _ := zw.Create("CompanyApp.exe")
	f.Write(bb)
	zw.Close()
	sum := sha256.Sum256(zbuf.Bytes())
	sumFile := hex.EncodeToString(sum[:]) + "  " + assetNames()[0] + "\n"
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/repos/o/r/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"tag_name": "v9.9.9", "body": "bad", "assets": []map[string]string{
			{"name": assetNames()[0], "browser_download_url": srv.URL + "/dl/zip"},
			{"name": assetNames()[0] + ".sha256", "browser_download_url": srv.URL + "/dl/sha"}}})
	})
	mux.HandleFunc("/dl/zip", func(w http.ResponseWriter, r *http.Request) { w.Write(zbuf.Bytes()) })
	mux.HandleFunc("/dl/sha", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(sumFile)) })
	writeJSON(filepath.Join(home, "config", "update.json"), UpdateConfig{Repo: "o/r", Auto: true, AutoSet: true, APIBase: srv.URL, WebBase: srv.URL})
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	ln.Close()
	env := append(os.Environ(), "COMPANYAPP_HOME="+home, "COMPANYAPP_PORT="+port, "COMPANYAPP_NOBROWSER=1", "COMPANYAPP_WATCH_SECONDS=6", "COMPANYAPP_UPDATE_SRC_OVERRIDE=1")
	proc := exec.Command(oldExe)
	proc.Dir, proc.Env = bindir, env
	if err := proc.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		proc.Process.Kill()
		if runtime.GOOS != "windows" {
			out, _ := exec.Command("pkill", "-f", oldExe).CombinedOutput()
			_ = out
		}
	})
	rlogPath := filepath.Join(home, "data", "logs", "restart.log")
	hc := &http.Client{Timeout: 3 * time.Second}
	deadline := time.Now().Add(100 * time.Second)
	ok := false
	for time.Now().Before(deadline) {
		time.Sleep(time.Second)
		rl, _ := os.ReadFile(rlogPath)
		if !strings.Contains(string(rl), "previous version started") {
			continue
		}
		resp, err := hc.Get("http://127.0.0.1:" + port + "/api/version")
		if err != nil {
			continue
		}
		var v struct{ Version string }
		json.NewDecoder(resp.Body).Decode(&v)
		resp.Body.Close()
		if v.Version == "9.9.8" {
			ok = true
			break
		}
	}
	rl, _ := os.ReadFile(rlogPath)
	ul, _ := os.ReadFile(filepath.Join(home, "data", "logs", "update.log"))
	if !ok {
		t.Fatalf("old version did not come back.\nrestart.log:\n%s\nupdate.log:\n%s", rl, ul)
	}
	if out, _ := exec.Command(oldExe, "--version").Output(); !strings.Contains(string(out), "9.9.8") {
		t.Fatalf("exe on disk is not the old version: %s", out)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "data", "bad-version.txt")); strings.TrimSpace(string(b)) != "9.9.9" {
		t.Fatal("bad version not recorded")
	}
	// it must not loop: wait through an update pass and make sure no second apply starts
	time.Sleep(5 * time.Second)
	ul, _ = os.ReadFile(filepath.Join(home, "data", "logs", "update.log"))
	if n := strings.Count(string(ul), "apply start 9.9.9"); n != 1 {
		t.Fatalf("expected exactly one apply attempt, got %d:\n%s", n, ul)
	}
}
