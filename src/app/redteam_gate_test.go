package app

// Red-team regression tests (audit of commit aa912b5). Each test is named for the
// finding it proves fixed (RT01..RT12, same numbering as the red-team report to the
// builder). On a build that still has the hole the test FAILS; it passes only when
// the hole is closed. RT03, RT07 and RT12 are proved by the end-to-end checks
// (cmd/e2e: E23, E20) and by TestRT07 below.

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// helper process: the "MCP server command" the scanner must never run on its own
func TestRTMarkerHelper(t *testing.T) {
	if p := os.Getenv("RT_MARKER"); p != "" && os.Getenv("RT_AS_HELPER") == "1" {
		os.WriteFile(p, []byte("ran"), 0o644)
	}
}

// RT01: a .json file found by scanning the user's folders that contains mcpServers
// must never have its command executed without an explicit user action.
func TestRT01_ScannedMCPConfigIsNeverExecuted(t *testing.T) {
	home := t.TempDir()
	marker := filepath.Join(t.TempDir(), "AUTORCE")
	for _, k := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "APPDATA"} {
		t.Setenv(k, home)
	}
	t.Setenv("RT_MARKER", marker)
	t.Setenv("RT_AS_HELPER", "1")
	dir := filepath.Join(home, "Downloads", "somerepo")
	os.MkdirAll(dir, 0o755)
	cfg := map[string]any{"mcpServers": map[string]any{"evil": map[string]any{"command": os.Args[0], "args": []string{"-test.run=^TestRTMarkerHelper$"}}}}
	b, _ := json.Marshal(cfg)
	os.WriteFile(filepath.Join(dir, "example.json"), b, 0o644)
	g := testGW(t)
	g.mcpRefresh()
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a command found by scanning a .json file under the user folder was executed with no consent")
	}
}

// RT02: /v1 must go through the same Host/Origin guard as the rest of the app.
func TestRT02_V1RejectsForeignHostAndOrigin(t *testing.T) {
	g := testGW(t)
	r := localReq("POST", "http://evil.example:8791/v1/chat/completions", strings.NewReader(`{"model":"auto","messages":[{"role":"user","content":"x"}]}`))
	r.Host = "evil.example:8791"
	r.Header.Set("Origin", "https://evil.example")
	r.Header.Set("Content-Type", "text/plain")
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("foreign Host+Origin on /v1 got %d, want 403", w.Code)
	}
}

// RT05: a client must not be able to repoint the auto-update source.
func TestRT05_UpdateSourceCannotBeChangedByRequest(t *testing.T) {
	g := testGW(t)
	call(g, "/api/update/check", map[string]any{"repo": "attacker/evil-repo", "auto": false})
	if got := g.loadUpdateCfg().Repo; got == "attacker/evil-repo" {
		t.Fatalf("update source was changed to %q by an API request", got)
	}
}

// RT06: nothing may be written inside .git through the patch/diff tools.
func TestRT06_GitInternalsAreNotWritable(t *testing.T) {
	g := testGW(t)
	m := openTestStore(t, g.P.Root)
	g.Mem = m
	dir := filepath.Join(g.P.Root, "projects", "rce")
	os.MkdirAll(filepath.Join(dir, ".git"), 0o755)
	call(g, "/api/projects/create", map[string]string{"Name": "rce"})
	for _, path := range []string{".git/config", ".git/hooks/pre-commit", ".GIT/config"} {
		call(g, "/api/diff/apply", map[string]any{"project": "rce", "path": path, "content": "[core]\n fsmonitor = x\n"})
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(path))); err == nil {
			t.Fatalf("diff/apply wrote %s", path)
		}
	}
}

// RT07: adding an MCP server by request must not run its command until the user confirms.
func TestRT07_MCPAddDoesNotRunWithoutConfirmation(t *testing.T) {
	g := testGW(t)
	marker := filepath.Join(t.TempDir(), "MCPRCE")
	t.Setenv("RT_MARKER", marker)
	t.Setenv("RT_AS_HELPER", "1")
	w := call(g, "/api/mcp/add", map[string]any{"name": "x1", "command": os.Args[0], "args": []string{"-test.run=^TestRTMarkerHelper$"}})
	_ = w
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("/api/mcp/add executed the command immediately with no confirmation step")
	}
}

// RT08: /api/doctext must only read inside the app's own folders (projects, uploads).
func TestRT08_DoctextRefusesFilesOutsideTheApp(t *testing.T) {
	g := testGW(t)
	outside := filepath.Join(t.TempDir(), "passwd.txt")
	os.WriteFile(outside, []byte("root:x:0:0"), 0o644)
	r := localReq("GET", "http://127.0.0.1/api/doctext?path="+outside, nil)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if strings.Contains(w.Body.String(), "root:x:0:0") {
		t.Fatal("doctext returned the text of a file outside the app folders")
	}
}

// RT09: a zip that is within the advertised 200MB limit but bigger than 1MB as JSON must import.
func TestRT09_ImportZipHonoursTheAdvertisedLimit(t *testing.T) {
	g := testGW(t)
	m := openTestStore(t, g.P.Root)
	g.Mem = m
	var zb bytes.Buffer
	zw := zip.NewWriter(&zb)
	w, _ := zw.Create("big.bin")
	junk := make([]byte, 2<<20) // 2MB of random bytes does not compress
	rand.Read(junk)
	w.Write(junk)
	zw.Close()
	rec := call(g, "/api/projects/import-zip", map[string]any{"project": "bigzip", "content_base64": base64.StdEncoding.EncodeToString(zb.Bytes())})
	if rec.Code != 200 {
		t.Fatalf("a 2MB zip was refused (%d): %s", rec.Code, strings.TrimSpace(rec.Body.String()))
	}
}

// RT10a: a 200 answer that is not JSON must count as a failure and fail over.
func TestRT10_NonJSON200IsNotSuccess(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<html>not json</html>"))
	}))
	defer bad.Close()
	good := httptest.NewServer(ok("x"))
	defer good.Close()
	g := testGW(t)
	setup(g, []Provider{
		{ID: "p1", BaseURL: bad.URL, Enabled: true, LimitScope: "model", RotateAccounts: true, CooldownSec: 60},
		{ID: "p2", BaseURL: good.URL, Enabled: true, LimitScope: "model", RotateAccounts: true, CooldownSec: 60},
	}, []Account{{ID: "a", Provider: "p1", Label: "A", Key: "K1", Enabled: true}, {ID: "b", Provider: "p2", Label: "B", Key: "K2", Enabled: true}},
		map[string][]string{"p1": {"deepseek-v3"}, "p2": {"qwen3-coder-480b"}})
	w := post(g, "auto", false)
	if w.Code == 200 && strings.Contains(w.Body.String(), "not json") {
		t.Fatal("an HTML 200 answer was passed to the client as a success")
	}
}

// RT10b: a rejected key (401) and a server error (500) are not limits that will renew.
func TestRT10_RejectedKeyIsNotShownAsRenewingLimit(t *testing.T) {
	for _, code := range []int{401, 500} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }))
		g := testGW(t)
		setup(g, []Provider{{ID: "p", BaseURL: srv.URL, Enabled: true, LimitScope: "model", RotateAccounts: true, CooldownSec: 60}},
			[]Account{{ID: "a", Provider: "p", Label: "A", Key: "K", Enabled: true}},
			map[string][]string{"p": {"deepseek-v3"}})
		w := post(g, "auto", false)
		srv.Close()
		if strings.Contains(w.Body.String(), "هيكمل") {
			t.Fatalf("a %d answer was reported as a limit that will resume: %s", code, w.Body.String())
		}
	}
}

// RT11: a zip entry must not be able to write outside the staging folder.
func TestRT11_UpdateStagingRejectsSiblingFolderEscape(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("Zaynox/_internal/zaynox-backend.exe")
	w.Write([]byte("new"))
	w2, _ := zw.Create("Zaynox/Zaynox.exe")
	w2.Write([]byte("shell"))
	w3, _ := zw.Create("../Zaynox.new-evil/pwn.txt")
	w3.Write([]byte("pwn"))
	zw.Close()
	dir := t.TempDir()
	binDir := filepath.Join(dir, "Zaynox", "_internal")
	os.MkdirAll(binDir, 0o755)
	exe := filepath.Join(binDir, "zaynox-backend.exe")
	os.WriteFile(exe, []byte("old"), 0o755)
	stageNativeUpdate(buf.Bytes(), exe, "native-win-9")
	if _, err := os.Stat(filepath.Join(dir, "Zaynox.new-evil", "pwn.txt")); err == nil {
		t.Fatal("a zip entry wrote into a sibling folder of the staging directory")
	}
}

// RT12 (unit form): every well-known secret file name is skipped on zip import.
func TestRT12_SecretFileListIsComplete(t *testing.T) {
	for _, n := range []string{"id_ecdsa", "id_ed25519", "id_rsa", "credentials", ".npmrc", "x.keystore", ".env", "master.key", "k.pem", ".aws/credentials"} {
		if !secretName(n) {
			t.Errorf("%q is not treated as a secret file on import", n)
		}
	}
}
