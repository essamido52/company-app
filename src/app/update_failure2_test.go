package app

// The rest of the update failure modes from the owner's list: every one of them must leave
// the app running, the running build untouched, and a plain Arabic line saying what
// happened and what happens next. One test per failure mode.

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// deadURL returns an address nothing listens on: connection refused, like a machine with
// no network or a proxy that is not there.
func deadURL(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := "http://" + ln.Addr().String()
	ln.Close()
	return addr
}

func nativeUI(t *testing.T) {
	t.Helper()
	old := NativeUI
	NativeUI = "1"
	t.Cleanup(func() { NativeUI = old })
}

// No network at all (DNS, proxy, refused): a plain line, and the app keeps working.
func TestFailureModeNetworkDownIsPlain(t *testing.T) {
	nativeUI(t)
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dead := deadURL(t)
	cfg := UpdateConfig{APIBase: dead, WebBase: dead, Repo: "o/r"}
	info := g.checkUpdateNetNative(cfg, UpdateInfo{Current: Version})
	if info.Available {
		t.Fatal("nothing can be available with no network")
	}
	if !strings.Contains(info.Error, "مفيش نت") || !strings.Contains(info.Error, "هراجع لوحدي") {
		t.Fatalf("the message must say the network is down and that the app retries by itself: %q", info.Error)
	}
	if d := g.nextCheckDelay(info); d <= 0 || d > updateCheckBackoff+time.Minute {
		t.Fatalf("after a network failure the next check must be one backoff away, got %v", d)
	}
}

// The body stalls after the headers (the owner's actual "context deadline exceeded"): a
// plain line, a bounded wait, and no half-read release list treated as real.
func TestFailureModeSlowBodyTimesOut(t *testing.T) {
	nativeUI(t)
	old := updCheckTimeout
	updCheckTimeout = 400 * time.Millisecond
	defer func() { updCheckTimeout = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		time.Sleep(2 * time.Second) // the body never arrives in time
	}))
	defer srv.Close()
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	cfg := UpdateConfig{APIBase: srv.URL, WebBase: srv.URL, Repo: "o/r"}
	info := g.checkUpdateNetNative(cfg, UpdateInfo{Current: Version})
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("a stalled body held the check for %v", d)
	}
	if info.Available || !strings.Contains(info.Error, "هراجع لوحدي") {
		t.Fatalf("a stalled body must be a plain retry message, got %q", info.Error)
	}
}

// Disk full and a locked folder are different problems and must not read as one.
func TestFailureModeDiskFullIsPlain(t *testing.T) {
	full := stagingErr(&os.PathError{Op: "write", Path: "x", Err: syscall.ENOSPC})
	if !strings.Contains(full.Error(), "مساحة") {
		t.Fatalf("a full disk must say so: %q", full.Error())
	}
	perm := stagingErr(&os.PathError{Op: "mkdir", Path: "x", Err: os.ErrPermission})
	if !strings.Contains(perm.Error(), "صلاحيات") {
		t.Fatalf("a locked folder must say so: %q", perm.Error())
	}
	other := stagingErr(&os.PathError{Op: "mkdir", Path: "x", Err: syscall.EINVAL})
	if !strings.Contains(other.Error(), "مجلد التثبيت") || !strings.Contains(other.Error(), "شغالة زي ما هي") {
		t.Fatalf("every staging error must say the current build still runs: %q", other.Error())
	}
}

// An install folder on another drive, or a path with spaces and Arabic: the swap script
// must carry absolute paths, because a relative one breaks the moment the helper runs
// from a different working directory.
func TestFailureModeSwapScriptUsesAbsolutePaths(t *testing.T) {
	root := t.TempDir()
	install := filepath.Join(root, "D drive", "Zaynox")
	binDir := filepath.Join(install, "_internal")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(binDir, "zaynox-backend.exe")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	script, err := stageNativeUpdate(testBundle(t), exe, "native-win-9")
	if err != nil {
		t.Fatalf("staging next to another path must work: %v", err)
	}
	b, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, install) {
		t.Fatalf("the swap script must name the install folder absolutely (%s):\n%s", install, s)
	}
	if !strings.Contains(s, install+".new") || !strings.Contains(s, install+".prev") {
		t.Fatalf("the script must name the staged and previous folders absolutely:\n%s", s)
	}
	if strings.Contains(s, `..\`) || strings.Contains(s, "../") {
		t.Fatalf("a relative path in the swap script breaks on another drive:\n%s", s)
	}
}

// The helper failed halfway (locked exe, antivirus): the next start says it plainly, keeps
// the evidence, and does not repeat the same old failure on every start.
func TestFailureModeSwapHelperFailureIsPlain(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	install := filepath.Join(t.TempDir(), "Zaynox")
	if err := os.MkdirAll(install, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(install, "Zaynox.exe")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := exePathFn
	exePathFn = func() (string, error) { return exe, nil }
	defer func() { exePathFn = old }()
	logPath := swapLogPath(install)
	if err := os.WriteFile(logPath, []byte("moving the install to .prev\r\nmove failed: access denied\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// a log from a previous run: the helper's own window (60s) plus the margin has passed,
	// so its silence is a verdict and not "still working"
	aged := time.Now().Add(-5 * time.Minute)
	os.Chtimes(logPath, aged, aged)
	g.surfaceSwapFailure()
	g.mu.Lock()
	st := g.updState
	g.mu.Unlock()
	if !strings.Contains(st, "التحديث اللي فات مكملش") || !strings.Contains(st, "هيعيد المحاولة لوحده") {
		t.Fatalf("a failed swap must say what happened and what happens next: %q", st)
	}
	// the log stays: it is the only record of where the helper stopped. A marker file
	// remembers the line already reported, so nothing is repeated on every start.
	if _, err := os.Stat(logPath); err != nil {
		t.Fatal("the swap log must be kept:", err)
	}
	if _, err := os.Stat(logPath + ".reported"); err != nil {
		t.Fatal("the reported step must be remembered:", err)
	}
	g.setUpdateState("")
	g.surfaceSwapFailure()
	g.mu.Lock()
	again := g.updState
	g.mu.Unlock()
	if again != "" {
		t.Fatalf("the same old failure must not be repeated on every start: %q", again)
	}
}

// The helper finished and deleted itself, so cmd exits non-zero. That is success, and it
// must never be shown as a failed install.
func TestFailureModeSwapDoneMarkerIsSuccess(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	install := filepath.Join(t.TempDir(), "Zaynox")
	if err := os.MkdirAll(install, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(install, "Zaynox.exe")
	os.WriteFile(exe, []byte("new"), 0o755)
	old := exePathFn
	exePathFn = func() (string, error) { return exe, nil }
	defer func() { exePathFn = old }()
	logPath := swapLogPath(install)
	os.WriteFile(logPath, []byte("moving the install to .prev\r\n"+swapDoneMarker+"\r\n"), 0o644)
	g.surfaceSwapFailure()
	g.mu.Lock()
	st := g.updState
	g.mu.Unlock()
	if st != "" {
		t.Fatalf("a completed swap must not be reported as a failure: %q", st)
	}
	if _, err := os.Stat(logPath + ".1"); err != nil {
		t.Fatal("a completed swap log must be archived")
	}
}

// The owner's screen kept the old failure after the install had worked. A confirmed
// install of the running version wins over an old line in the swap log.
func TestFailureModeConfirmedInstallBeatsAnOldFailureLine(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	install := filepath.Join(t.TempDir(), "Zaynox")
	os.MkdirAll(install, 0o755)
	exe := filepath.Join(install, "Zaynox.exe")
	os.WriteFile(exe, []byte("new"), 0o755)
	old := exePathFn
	exePathFn = func() (string, error) { return exe, nil }
	defer func() { exePathFn = old }()
	good := "اتثبت " + Version + " الساعة 01:30"
	g.mu.Lock()
	g.lastApply = good
	g.mu.Unlock()
	logPath := swapLogPath(install)
	os.WriteFile(logPath, []byte("move failed: access denied\r\n"), 0o644)
	g.surfaceSwapFailure()
	g.mu.Lock()
	got := g.lastApply
	g.mu.Unlock()
	if got != good {
		t.Fatalf("a confirmed install must not be overwritten by an old failure: %q", got)
	}
}

// The process died mid-swap (killed, power loss): the old build is what came up, so there
// is no success to record, and the next attempt stages over the leftover cleanly.
func TestFailureModeKilledMidSwapLeavesNoFalseSuccess(t *testing.T) {
	oldV := Version
	Version = "native-win-43"
	defer func() { Version = oldV }()
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g.appliedVersion = "native-win-44" // handed off, but this process came up on 43
	g.lastApply = "فشل التثبيت: context deadline exceeded (21:41:15)"
	g.reconcileInstall()
	g.mu.Lock()
	got, applied := g.lastApply, g.appliedVersion
	g.mu.Unlock()
	if strings.Contains(got, "اتثبت") {
		t.Fatalf("a swap that did not take must not be recorded as installed: %q", got)
	}
	if applied != "" {
		t.Fatal("the handoff must be cleared once it has been judged")
	}
	// the leftover half bundle must not block the next attempt
	root := t.TempDir()
	install := filepath.Join(root, "Zaynox")
	binDir := filepath.Join(install, "_internal")
	os.MkdirAll(binDir, 0o755)
	exe := filepath.Join(binDir, "zaynox-backend.exe")
	os.WriteFile(exe, []byte("old"), 0o755)
	os.MkdirAll(filepath.Join(install+".new", "_internal"), 0o755)
	os.WriteFile(filepath.Join(install+".new", "_internal", "half.exe"), []byte("half"), 0o755)
	if _, err := stageNativeUpdate(testBundle(t), exe, "native-win-44"); err != nil {
		t.Fatalf("a leftover stage must not block the next attempt: %v", err)
	}
	if _, err := os.Stat(filepath.Join(install+".new", "_internal", "half.exe")); err == nil {
		t.Fatal("a half-written file from the killed attempt must not survive into the new stage")
	}
}

// A version that rolled back is not installed again in a loop, and a different version is
// still allowed; clearing the mark makes it installable again.
func TestFailureModeRestartLoopStopsAtTheBadVersionMark(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badVersionPath(g.P.Data()), []byte("native-win-44\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !g.isBadVersion("native-win-44") {
		t.Fatal("the rolled-back version must be skipped")
	}
	if g.isBadVersion("native-win-45") {
		t.Fatal("a newer version must still be installable")
	}
	os.Remove(badVersionPath(g.P.Data()))
	if g.isBadVersion("native-win-44") {
		t.Fatal("clearing the mark must make the version installable again")
	}
}

// Rollback puts the previous build back in place, and says plainly when there is none.
func TestFailureModeRollbackRestoresThePreviousBuild(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "Zaynox.exe")
	os.WriteFile(exe, []byte("new"), 0o755)
	os.WriteFile(prevPath(exe), []byte("old"), 0o755)
	if err := RollbackExe(exe); err != nil {
		t.Fatalf("rollback must work when a previous build exists: %v", err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "old" {
		t.Fatal("the previous build must be back in place")
	}
	only := filepath.Join(dir, "Only.exe")
	os.WriteFile(only, []byte("only"), 0o755)
	err := RollbackExe(only)
	if err == nil || !strings.Contains(err.Error(), "مفيش نسخة قديمة") {
		t.Fatalf("no previous build must be a plain Arabic line, got %v", err)
	}
	if b, _ := os.ReadFile(only); string(b) != "only" {
		t.Fatal("a failed rollback must leave the running build untouched")
	}
}

// Old native-win-N tags, new tags and classic semver all compare correctly, in both
// directions, so an update is never offered backwards and never hidden.
func TestFailureModeVersionComparisonAcrossTagSchemes(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"native-win-43", "native-win-9", true},
		{"native-win-9", "native-win-43", false},
		{"native-win-43", "native-win-43", false},
		{"native-win-43", "0.12.4", true},
		{"0.12.4", "native-win-43", false},
		{"0.13.0", "0.12.4", true},
		{"native-win-x", "native-win-9", false},
	}
	for _, c := range cases {
		if got := tagBetter(c.a, c.b); got != c.want {
			t.Errorf("tagBetter(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

// The atom feed being down must not hide a release the API reports.
func TestFailureModeAtomDownStillFindsTheRelease(t *testing.T) {
	oldV := Version
	Version = "native-win-42"
	defer func() { Version = oldV }()
	nativeUI(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/releases") && !strings.Contains(r.URL.Path, "/download/") {
			asset := assetNames()[0]
			w.Write([]byte(`[{"tag_name":"native-win-43","assets":[` +
				`{"name":"` + asset + `","browser_download_url":"http://x/z.zip"},` +
				`{"name":"` + asset + `.sha256","browser_download_url":"http://x/z.zip.sha256"}]}]`))
			return
		}
		w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := UpdateConfig{APIBase: srv.URL, WebBase: deadURL(t), Repo: "o/r"}
	info := g.checkUpdateNetNative(cfg, UpdateInfo{Current: Version})
	if info.Latest != "native-win-43" || !info.Available {
		t.Fatalf("a dead atom feed must not hide the release the API reports: %+v", info)
	}
}

// A second copy of the app (a double-click while the first is running) must never run its
// own update loop: two loops would double the requests and could both swap the install.
func TestFailureModeSecondInstanceNeverChecksForUpdates(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g.updateSrcOverride = true
	g.saveUpdateCfg(UpdateConfig{APIBase: srv.URL, WebBase: srv.URL, Repo: "o/r"})
	primary := make(chan struct{}) // never closed: this process does not own the port
	go g.updateLoop(primary)
	time.Sleep(300 * time.Millisecond)
	if n := atomic.LoadInt32(&hits); n != 0 {
		t.Fatalf("a second instance made %d update requests", n)
	}
}

// A check must not hold the state lock: a running build and the UI keep working while the
// network is slow.
func TestFailureModeSlowCheckKeepsTheAppResponsive(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(400 * time.Millisecond)
		w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := UpdateConfig{APIBase: srv.URL, WebBase: srv.URL, Repo: "o/r"}
	done := make(chan struct{})
	go func() {
		g.checkUpdateNetNative(cfg, UpdateInfo{Current: Version})
		close(done)
	}()
	time.Sleep(100 * time.Millisecond) // the request is in flight
	start := time.Now()
	g.saveState()
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Fatalf("the app waited %v behind a network check", d)
	}
	<-done
}

// A running build holds the update: no swap in the middle of a project, and the pending
// update stays on screen.
func TestFailureModeCheckWhileAProjectRunsDoesNotSwap(t *testing.T) {
	oldV := Version
	Version = "0.1.0"
	defer func() { Version = oldV }()
	nativeUI(t)
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := g.engine()
	e.mu.Lock()
	e.runs["p"] = &Run{st: RunState{Project: "p", Status: "running"}}
	e.mu.Unlock()
	g.mu.Lock()
	g.lastUpdate = UpdateInfo{Available: true, Latest: "0.2.0", zipURL: "u", sumURL: "s"}
	g.lastCheckAt = time.Now()
	g.mu.Unlock()
	called := false
	oldSpawn := spawnDetachedFn
	spawnDetachedFn = func(string) error { called = true; return nil }
	defer func() { spawnDetachedFn = oldSpawn }()
	info, _ := g.autoUpdatePass(time.Time{})
	if called {
		t.Fatal("an update must not swap while a build is running")
	}
	if !info.Available {
		t.Fatal("the pending update must stay visible while the build runs")
	}
}

// A clock that jumped (or a reset header with a wild time) must not park the updater for
// days: the pause is capped, so the owner is never stuck on an old build.
func TestFailureModeClockSkewDoesNotParkTheUpdater(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := g.loadUpdateCfg()
	cfg.Repo = "o/r"
	cfg.BlockedUntil = time.Now().Add(72 * time.Hour).Format(time.RFC3339)
	g.saveUpdateCfg(cfg)
	d := g.nextCheckDelay(UpdateInfo{})
	if d <= 0 {
		t.Fatalf("the next check must still be scheduled, got %v", d)
	}
	if d > rateLimitMax+time.Minute {
		t.Fatalf("a 72-hour pause was honoured in full (%v): a skewed clock would freeze updates", d)
	}
}

// A refused connection must be recognised by its OS error number, not its wording: Windows
// says "connectex: No connection could be made because the target machine actively refused
// it" where Linux says "connection refused". Same errno (syscall.ECONNREFUSED carries the
// WSA number 10061 on Windows), so the classifier has to work from the error, not the text.
func TestFailureModeRefusedIsClassifiedOnEveryPlatform(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: &os.SyscallError{Syscall: "connect", Err: syscall.ECONNREFUSED}}
	if !isNetErr(refused) {
		t.Fatal("a refused connection must be classified as a network problem on every platform")
	}
	if !isNetErr(errors.New("dial tcp 1.2.3.4:443: connectex: No connection could be made because the target machine actively refused it")) {
		t.Fatal("the Windows wording must be recognised even when no errno is wrapped")
	}
	if isNetErr(errors.New("the release list is empty")) {
		t.Fatal("a data problem must not be classified as a network problem")
	}
}
