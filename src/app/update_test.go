package app

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeRelease(t *testing.T, tag, script string, badSum bool) *httptest.Server {
	var zb bytes.Buffer
	zw := zip.NewWriter(&zb)
	f, _ := zw.Create("CompanyApp/CompanyApp.exe")
	f.Write(fakeProgramBytes(t, script))
	zw.Close()
	sum := sha256.Sum256(zb.Bytes())
	hexs := hex.EncodeToString(sum[:])
	if badSum {
		hexs = strings.Repeat("0", 64)
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/releases/latest"):
			fmt.Fprintf(w, `{"tag_name":"%s","body":"ميزات جديدة","assets":[{"name":"%s","browser_download_url":"%s/dl/zip"},{"name":"%s.sha256","browser_download_url":"%s/dl/sum"}]}`, tag, assetNames()[0], srv.URL, assetNames()[0], srv.URL)
		case r.URL.Path == "/dl/zip":
			w.Write(zb.Bytes())
		case r.URL.Path == "/dl/sum":
			fmt.Fprintf(w, "%s  %s\n", hexs, assetNames()[0])
		default:
			http.NotFound(w, r)
		}
	}))
	return srv
}

func TestVersionCompare(t *testing.T) {
	if !newer("v0.10.0", "0.9.9") || newer("0.2.0", "0.2.0") || newer("0.1.9", "0.2.0") || newer("junk", "0.2.0") {
		t.Fatal("semver compare wrong")
	}
}

func TestUpdateAppliesAndKeepsData(t *testing.T) {
	g := testGW(t)
	srv := fakeRelease(t, "v9.9.9", "#!/bin/sh\necho CompanyApp 9.9.9\n# padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding padding\n", false)
	defer srv.Close()
	g.saveUpdateCfg(UpdateConfig{Repo: "me/app", APIBase: srv.URL})
	info := g.CheckUpdate()
	if !info.Available || info.Latest != "9.9.9" || info.Error != "" {
		t.Fatalf("%+v", info)
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "CompanyApp.exe")
	os.WriteFile(exe, []byte("OLD-EXE"), 0o755)
	os.MkdirAll(filepath.Join(dir, "data"), 0o755)
	os.WriteFile(filepath.Join(dir, "data", "keep.txt"), []byte("user data"), 0o644)
	if err := g.ApplyUpdate(info, exe); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(exe)
	if !strings.Contains(string(b), "9.9.9") {
		t.Fatal("exe not replaced")
	}
	if p, _ := os.ReadFile(filepath.Join(dir, "CompanyApp.prev.exe")); string(p) != "OLD-EXE" {
		t.Fatal("previous exe not kept")
	}
	if k, _ := os.ReadFile(filepath.Join(dir, "data", "keep.txt")); string(k) != "user data" {
		t.Fatal("user data touched")
	}
	if err := RollbackExe(exe); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "OLD-EXE" {
		t.Fatal("rollback failed")
	}
}

func TestUpdateRefusedOnBadChecksumOrBrokenBinary(t *testing.T) {
	g := testGW(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "CompanyApp.exe")
	os.WriteFile(exe, []byte("OLD-EXE"), 0o755)
	for name, tc := range map[string]struct {
		script string
		bad    bool
	}{"bad sum": {"#!/bin/sh\necho CompanyApp 9.9.9\n" + strings.Repeat("#x\n", 600), true}, "wrong version": {"#!/bin/sh\necho CompanyApp 1.0.0\n" + strings.Repeat("#x\n", 600), false}, "not runnable": {strings.Repeat("garbage", 300), false}} {
		srv := fakeRelease(t, "v9.9.9", tc.script, tc.bad)
		g.saveUpdateCfg(UpdateConfig{Repo: "me/app", APIBase: srv.URL})
		info := g.CheckUpdate()
		if err := g.ApplyUpdate(info, exe); err == nil {
			t.Fatalf("%s: update accepted", name)
		}
		if b, _ := os.ReadFile(exe); string(b) != "OLD-EXE" {
			t.Fatalf("%s: current exe damaged", name)
		}
		srv.Close()
	}
}

func TestUpdateNoRepoConfigured(t *testing.T) {
	g := testGW(t)
	g.saveUpdateCfg(UpdateConfig{Repo: "bad repo!"})
	if info := g.CheckUpdate(); info.Error == "" || info.Available {
		t.Fatalf("%+v", info)
	}
}

func TestOldUpdateConfigOffIsIgnored(t *testing.T) {
	g := &Gateway{P: Paths{Root: t.TempDir()}}
	os.MkdirAll(g.P.Config(), 0o755)
	os.WriteFile(g.updateCfgPath(), []byte(`{"repo":"a/b","auto":false}`), 0o644)
	if !g.loadUpdateCfg().Auto {
		t.Fatal("old saved auto=false must not turn auto-update off")
	}
	os.WriteFile(g.updateCfgPath(), []byte(`{"repo":"a/b","auto":false,"auto_set":true}`), 0o644)
	if !g.loadUpdateCfg().Auto {
		t.Fatal("auto-update is always on (zero clicks): even a saved explicit off must be ignored")
	}
}

func TestUpdateCheckCachesPendingAndSurvivesErrors(t *testing.T) {
	g := testGW(t)
	srv := fakeRelease(t, "v9.9.9", "#!/bin/sh\necho CompanyApp 9.9.9\n"+strings.Repeat("#x\n", 600), false)
	defer srv.Close()
	g.saveUpdateCfg(UpdateConfig{Repo: "me/app", APIBase: srv.URL})
	info := g.CheckUpdate()
	if !info.Available {
		t.Fatalf("first check: %+v", info)
	}
	srv.Close() // now every network check fails
	info2 := g.CheckUpdate()
	if !info2.Available || info2.Latest != "9.9.9" {
		t.Fatalf("pending update must stay visible from cache: %+v", info2)
	}
	info3 := g.checkUpdate(true) // forced: the error is kept but the update stays visible
	if info3.Error == "" || !info3.Available {
		t.Fatalf("forced check must keep the pending update with the error: %+v", info3)
	}
}

func TestIsNetErr(t *testing.T) {
	if !isNetErr(&url.Error{Op: "Get", URL: "http://x", Err: &net.DNSError{IsNotFound: true}}) {
		t.Fatal("DNS error must count as a network error")
	}
	if !isNetErr(errors.New(`dial tcp: lookup api.github.com: no such host`)) {
		t.Fatal("Mo's exact banner error must count as a network error")
	}
	if isNetErr(errors.New("السيرفر رد بـ 404")) {
		t.Fatal("a server response is not a network error")
	}
}

func TestDohLookupVia(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/dns-json")
		io.WriteString(w, `{"Answer":[{"data":"1.2.3.4"},{"data":"not-an-ip"},{"data":"::1"},{"data":"5.6.7.8"}]}`)
	}))
	defer srv.Close()
	ips, err := dohLookupVia([]string{srv.URL}, "example.com")
	if err != nil || len(ips) != 2 || ips[0] != "1.2.3.4" || ips[1] != "5.6.7.8" {
		t.Fatalf("ips=%v err=%v", ips, err)
	}
	if _, err := dohLookupVia([]string{"http://127.0.0.1:1/x"}, "example.com"); err == nil {
		t.Fatal("a dead DoH endpoint must return an error")
	}
}

// Mo's banner showed a raw DNS error: the user must see the friendly retry message instead.
func TestUpdateNetErrorIsFriendly(t *testing.T) {
	old := dohEndpoints
	dohEndpoints = []string{"http://127.0.0.1:1/dns-query"} // dead: the dial retry fails fast
	defer func() { dohEndpoints = old }()
	g := &Gateway{P: Paths{Root: t.TempDir()}, updateSrcOverride: true}
	writeJSON(g.updateCfgPath(), UpdateConfig{Repo: "x/y", APIBase: "http://nonexistent.invalid", WebBase: "http://127.0.0.1", Auto: true})
	info := g.checkUpdateNet()
	if info.Error != updateNetMsg {
		t.Fatalf("got %q", info.Error)
	}
}

// The whole zero-click path end to end: an OLD version sees a new release and,
// with no click at all, downloads it, verifies it, swaps the exe and restarts.
func TestAutoUpdatePassInstallsAndRestartsByItself(t *testing.T) {
	g := testGW(t)
	script := "#!/bin/sh\necho CompanyApp 9.9.9\n" + strings.Repeat("# padding padding padding padding\n", 40)
	srv := fakeRelease(t, "v9.9.9", script, false)
	defer srv.Close()
	g.saveUpdateCfg(UpdateConfig{Repo: "me/app", APIBase: srv.URL})
	dir := t.TempDir()
	exe := filepath.Join(dir, "CompanyApp.exe")
	os.WriteFile(exe, []byte("OLD-EXE"), 0o755)

	oldExeFn, oldRestartFn, oldVersion := exePathFn, restartFn, Version
	exePathFn = func() (string, error) { return exe, nil }
	restarted := false
	restartFn = func(string) { restarted = true }
	Version = "0.4.9" // an old release that must update by itself
	defer func() { exePathFn, restartFn, Version = oldExeFn, oldRestartFn, oldVersion }()

	info, fail := g.autoUpdatePass(time.Time{})
	if !fail.IsZero() || info.Error != "" {
		t.Fatalf("pass failed: info=%+v fail=%v", info, fail)
	}
	if !restarted {
		t.Fatal("the app must restart by itself, zero clicks")
	}
	if b, _ := os.ReadFile(exe); !strings.Contains(string(b), "9.9.9") {
		t.Fatal("exe was not swapped to the new version")
	}
	if !g.lastUpdate.Available || g.lastUpdate.Latest != "9.9.9" {
		t.Fatalf("banner must only inform: %+v", g.lastUpdate)
	}

	// a second pass on the new version must do nothing (no restart loop)
	restarted = false
	g2 := testGW(t)
	g2.saveUpdateCfg(UpdateConfig{Repo: "me/app", APIBase: srv.URL})
	Version = "9.9.9"
	if _, fail := g2.autoUpdatePass(time.Time{}); !fail.IsZero() {
		t.Fatal("second pass failed")
	}
	if restarted {
		t.Fatal("already-current version must never reinstall")
	}
}

// TestUpdateCheckNeverHangsOnASilentServer locks the 0.6.x Settings-page bug: a server
// that accepts the connection and never answers must make the check FAIL VISIBLY within
// the hard deadline, never leave "checking now..." up forever.
func TestUpdateCheckNeverHangsOnASilentServer(t *testing.T) {
	silent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done() // accepts, answers nothing; returns when the client gives up
	}))
	defer silent.Close()
	g := testGW(t)
	writeJSON(g.updateCfgPath(), UpdateConfig{Repo: "o/r", APIBase: silent.URL, WebBase: silent.URL, Auto: true})
	old := updCheckTimeout
	updCheckTimeout = 2 * time.Second
	defer func() { updCheckTimeout = old }()
	start := time.Now()
	info := g.checkUpdateNet()
	elapsed := time.Since(start)
	if info.Error == "" {
		t.Fatal("a silent server must produce a visible error")
	}
	if elapsed > 15*time.Second {
		t.Fatalf("check took %v against a silent server", elapsed)
	}
}

// TestUpdateLogEndpointServesBothLogs covers the settings-page log viewer.
func TestUpdateLogEndpointServesBothLogs(t *testing.T) {
	g := testGW(t)
	g.updateLog("line one")
	g.updateLog("line two")
	srv := httptest.NewServer(g.Handler())
	defer srv.Close()
	resp, err := srv.Client().Get(srv.URL + "/api/update/log")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var m map[string][]string
	json.NewDecoder(resp.Body).Decode(&m)
	up := strings.Join(m["update"], "\n")
	if !strings.Contains(up, "line one") || !strings.Contains(up, "line two") {
		t.Fatalf("update log tail: %v", m)
	}
	if len(m["restart"]) == 0 {
		t.Fatal("restart log must always answer, even when missing")
	}
}

// handoff15: the live feed has ONLY winbuild-N entries; the fallback must read them
// from entry links, treat winbuild-N as a hint for native-win-N, then HEAD-probe the
// real download URLs and offer only a version whose zip AND .sha256 exist.
func TestAtomFallbackHintsAndProbe(t *testing.T) {
	feed := `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry>
    <title>winbuild-14</title>
    <link rel="alternate" type="text/html" href="https://github.com/essamido52/company-app/releases/tag/winbuild-14"/>
  </entry>
  <entry>
    <title>winbuild-13</title>
    <link rel="alternate" type="text/html" href="https://github.com/essamido52/company-app/releases/tag/winbuild-13"/>
  </entry>
  <entry>
    <title>winbuild-7</title>
    <link rel="alternate" type="text/html" href="https://github.com/essamido52/company-app/releases/tag/winbuild-7"/>
  </entry>
</feed>`
	nums := atomWinbuildHints([]byte(feed))
	if len(nums) != 3 || nums[0] != 14 || nums[1] != 13 || nums[2] != 7 {
		t.Fatalf("hints wrong: %v", nums)
	}
	// fake GitHub: only native-win-14 assets exist (200 on HEAD); everything else 404
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/releases.atom") {
			w.Write([]byte(feed))
			return
		}
		if strings.Contains(r.URL.Path, "/releases/download/native-win-14/") {
			w.WriteHeader(302)
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := UpdateConfig{Repo: "essamido52/company-app", WebBase: srv.URL}
	rels, err := g.fetchReleasesAtom(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(rels) != 1 || rels[0].Tag != "native-win-14" {
		t.Fatalf("expected native-win-14 only, got %+v", rels)
	}
	if len(rels[0].Assets) == 0 || !strings.Contains(rels[0].Assets[0].URL, "/releases/download/native-win-14/") {
		t.Fatalf("asset URL not built from the tag: %+v", rels[0].Assets)
	}
}
