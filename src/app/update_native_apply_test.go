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
	"strings"
	"testing"
	"unicode"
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
	g, err := newTestGateway(t, t.TempDir())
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

// Regression for win-16's dead updater: the workflow's Compress-Archive writes
// BACKSLASH separators plus a backslash-terminated dir entry (PySide6\plugins\).
// That dir entry was written as an empty FILE, the next file under it failed
// ENOTDIR, and staging died halfway — no swap script, broken half-bundle.
func TestStageNativeUpdateBackslashZip(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	mk := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(content))
	}
	mk("Zaynox\\Zaynox.exe", "shell")
	mk("Zaynox\\_internal\\base_library.zip", "lib")
	mk("Zaynox\\_internal\\PySide6\\plugins\\", "") // the killer entry: dir with trailing backslash
	mk("Zaynox\\_internal\\PySide6\\plugins\\generic\\qtuiotouchplugin.dll", "dll")
	mk("Zaynox\\_internal\\shiboken6\\shiboken6.abi3.dll", "dll2")
	mk("Zaynox\\_internal\\zaynox-backend.exe", "backend")
	zw.Close()

	dir := t.TempDir()
	binDir := filepath.Join(dir, "Zaynox", "_internal")
	os.MkdirAll(binDir, 0o755)
	exe := filepath.Join(binDir, "zaynox-backend.exe")
	os.WriteFile(exe, []byte("old"), 0o755)

	if _, err := stageNativeUpdate(buf.Bytes(), exe, "native-win-17"); err != nil {
		t.Fatal("backslash zip must stage cleanly:", err)
	}
	st := filepath.Join(dir, "Zaynox.new")
	for _, k := range []string{"Zaynox.exe", "_internal/base_library.zip", "_internal/PySide6/plugins/generic/qtuiotouchplugin.dll", "_internal/shiboken6/shiboken6.abi3.dll", "_internal/zaynox-backend.exe"} {
		if _, err := os.Stat(filepath.Join(st, filepath.FromSlash(k))); err != nil {
			t.Fatal("staged file missing:", k, err)
		}
	}
	if fi, err := os.Stat(filepath.Join(st, "_internal", "PySide6", "plugins")); err != nil || !fi.IsDir() {
		t.Fatal("plugins must be a directory, not the old empty-file bug")
	}
}

// Full-artifact shape: a zip built the way the Windows workflow builds it
// (Compress-Archive: backslashes, a trailing-backslash directory entry, the Qt
// plugin tree and the backend exe). The fixture is generated here, so the test
// runs on any machine and never skips for a missing local file.
func TestStageRealWin17Zip(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	mk := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(content))
	}
	mk(`Zaynox\Zaynox.exe`, "shell")
	mk(`Zaynox\_internal\base_library.zip`, "lib")
	mk(`Zaynox\_internal\PySide6\plugins\`, "")
	mk(`Zaynox\_internal\PySide6\plugins\generic\qtuiotouchplugin.dll`, "dll")
	mk(`Zaynox\_internal\PySide6\plugins\platforms\qwindows.dll`, "dll")
	mk(`Zaynox\_internal\shiboken6\shiboken6.abi3.dll`, "dll2")
	mk(`Zaynox\_internal\zaynox-backend.exe`, "backend")
	mk(`Zaynox\_internal\python312.dll`, "py")
	mk(`Zaynox\_internal\icons\app.png`, "png")
	zw.Close()

	dir := t.TempDir()
	binDir := filepath.Join(dir, "Zaynox", "_internal")
	os.MkdirAll(binDir, 0o755)
	exe := filepath.Join(binDir, "zaynox-backend.exe")
	os.WriteFile(exe, []byte("old"), 0o755)
	if _, err := stageNativeUpdate(buf.Bytes(), exe, "native-win-17"); err != nil {
		t.Fatal("the full artifact must stage cleanly:", err)
	}
	st := filepath.Join(dir, "Zaynox.new")
	for _, k := range []string{
		"Zaynox.exe", "_internal/base_library.zip", "_internal/PySide6/plugins/generic/qtuiotouchplugin.dll",
		"_internal/PySide6/plugins/platforms/qwindows.dll", "_internal/shiboken6/shiboken6.abi3.dll",
		"_internal/zaynox-backend.exe", "_internal/python312.dll", "_internal/icons/app.png",
	} {
		if _, err := os.Stat(filepath.Join(st, filepath.FromSlash(k))); err != nil {
			t.Fatalf("staged file missing: %s (%v)", k, err)
		}
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	want := 0
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, `\`, "/")
		if !f.FileInfo().IsDir() && !strings.HasSuffix(name, "/") {
			want++
		}
	}
	n := 0
	filepath.Walk(st, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			n++
		}
		return nil
	})
	// the staged bundle also carries the version marker the retry path reads on start
	if n != want+1 {
		t.Fatalf("expected %d staged files from the artifact plus the version marker, got %d", want, n)
	}
}

// Regression for the owner's silent "found the release, nothing happened": the swap
// helper only killed two pids, so any other process still running an exe from inside the
// install folder kept Windows from renaming it, every retry failed, the old bundle came
// back and nothing was said. The helper must clear the whole install tree and leave a
// trail when it still fails.
func TestSwapScriptClearsTheInstallTree(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("Zaynox/_internal/zaynox-backend.exe")
	w.Write([]byte("new"))
	w2, _ := zw.Create("Zaynox/Zaynox.exe")
	w2.Write([]byte("shell"))
	zw.Close()
	dir := t.TempDir()
	binDir := filepath.Join(dir, "Zaynox", "_internal")
	os.MkdirAll(binDir, 0o755)
	exe := filepath.Join(binDir, "zaynox-backend.exe")
	os.WriteFile(exe, []byte("old"), 0o755)
	oldRepo := DefaultRepo
	DefaultRepo = "essamido52/company-app"
	defer func() { DefaultRepo = oldRepo }()
	script, err := stageNativeUpdate(buf.Bytes(), exe, "native-win-9")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{
		"taskkill /PID ",                          // targeted, never /T: a tree kill reaches the helper itself // the whole tree under the shell, not just its pid
		"Zaynox-swap-kill.ps1",                    // z276: كل عملية من مجلد التثبيت، بمسار مطبّع
		`cd /d "%TEMP%"`,                          // never run from inside the folder being replaced
		"swap helper started",                     // the very first line proves the helper ran at all
		"waiting for the window to exit",          // the window, not just the engine: the files are its     // it waits for the process, it does not race it
		"backing up the current bundle to .prev",  // the old bundle is copied, not moved
		"copying the new files over the old ones", // file by file, so a locked folder cannot stop it
		"copying the exe last",
		"starting the new build",
		"checking that port",      // z276: النجاح بالنسخة على البورت، مش باسم عملية
		"Zaynox-swap-version.ps1", // فحص النسخة نفسه
		"putting the backup back", // a build that dies takes the old one back automatically
		swapDoneMarker,            // the outcome is written before the helper deletes itself
		`del "%~f0" & exit /b 0`,  // self-delete and exit on one line: exit 1 was being read as a failure
		"copy attempt",            // each failed attempt leaves a line
		"Zaynox-swap.log",         // and the final failure is named next to the install
		swapNeedsManualMarker,     // one line for the owner, with the release link
		"/releases/latest",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("swap script missing %q:\n%s", want, s)
		}
	}
	// the old design moved the whole install folder while it was in use, which fails on a
	// real machine whenever anything still holds a file inside it
	if strings.Contains(s, `move "`+filepath.Join(dir, "Zaynox")+`"`) {
		t.Fatalf("the helper must not move the install folder:\n%s", s)
	}
	// the last self-delete is the one after the outcome line: the helper now has an
	// earlier exit path too (the window never closed), which writes its own line first
	if strings.Index(s, swapDoneMarker) > strings.LastIndex(s, `del "%~f0"`) {
		t.Fatalf("the success line comes after the self-delete:\n%s", s)
	}
}

// A swap that failed last run must be visible on the next start, not only in a log file.
func TestSurfaceSwapFailureReportsIt(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	binDir := filepath.Join(g.P.Root, "Zaynox", "_internal")
	os.MkdirAll(binDir, 0o755)
	exe := filepath.Join(binDir, "zaynox-backend.exe")
	os.WriteFile(exe, []byte("old"), 0o755)
	oldExe := exePathFn
	exePathFn = func() (string, error) { return exe, nil }
	defer func() { exePathFn = oldExe }()

	g.surfaceSwapFailure() // nothing to report: no state is written
	g.mu.Lock()
	before := g.updState
	g.mu.Unlock()
	if before != "" {
		t.Fatalf("no swap log, yet the state changed to %q", before)
	}

	logp := swapLogPath(filepath.Join(g.P.Root, "Zaynox"))
	os.WriteFile(logp, []byte("old line\r\n"+`06/12/2026 21:03:11.22 swap failed after 20 tries`+"\r\n"), 0o644)
	g.surfaceSwapFailure()
	g.mu.Lock()
	got := g.updState
	g.mu.Unlock()
	// the panel is Arabic: the helper's English step must not reach it, but it must
	// still be in update.log as the last step the helper reached
	if !strings.Contains(got, "مكملش") || !strings.Contains(got, "التبديل فشل") {
		t.Fatalf("the failed swap was not reported: %q", got)
	}
	for _, r := range got {
		if unicode.Is(unicode.Latin, r) {
			t.Fatalf("the panel message still has Latin letters: %q", got)
		}
	}
	if lg, _ := os.ReadFile(filepath.Join(g.P.Logs(), "update.log")); !strings.Contains(string(lg), "swap failed after 20 tries") {
		t.Fatalf("the last step the helper reached must be in the log: %s", lg)
	}
	// the log stays on disk: deleting it on every start destroyed the record of where the
	// helper stopped, which is exactly what made the Windows failure unreadable
	if _, err := os.Stat(logp); err != nil {
		t.Fatal("the swap log must be kept:", err)
	}
	if _, err := os.Stat(logp + ".reported"); err != nil {
		t.Fatal("the reported step must be remembered:", err)
	}
	// and the same failure is still not repeated on every start
	g.mu.Lock()
	g.updState = ""
	g.mu.Unlock()
	g.surfaceSwapFailure()
	g.mu.Lock()
	again := g.updState
	g.mu.Unlock()
	if again != "" {
		t.Fatalf("the same failure was reported twice: %q", again)
	}
}

// A helper that finished writes the success line and then deletes itself, which makes cmd
// exit non-zero. That must never reach the owner as a failed install.
func TestSurfaceSwapFailureTreatsAFinishedSwapAsSuccess(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	binDir := filepath.Join(g.P.Root, "Zaynox", "_internal")
	os.MkdirAll(binDir, 0o755)
	exe := filepath.Join(binDir, "zaynox-backend.exe")
	os.WriteFile(exe, []byte("new"), 0o755)
	oldExe := exePathFn
	exePathFn = func() (string, error) { return exe, nil }
	defer func() { exePathFn = oldExe }()

	logp := swapLogPath(filepath.Join(g.P.Root, "Zaynox"))
	os.WriteFile(logp, []byte("old line\r\n"+`06/12/2026 21:03:11.22 `+swapDoneMarker+"\r\n"), 0o644)
	g.surfaceSwapFailure()
	g.mu.Lock()
	got := g.updState
	g.mu.Unlock()
	if got != "" {
		t.Fatalf("a finished swap was reported as a problem: %q", got)
	}
	if _, err := os.Stat(logp); err == nil {
		t.Fatal("the log of a finished swap must be archived, not left to be re-read")
	}
}

// The launch line is the trap that stopped the update dead on a real machine: Go escapes
// quotes the C-runtime way, cmd.exe does not understand that escaping, and it exits
// before running the script, leaving an untouched .bat and no log behind.
func TestSwapCmdLineIsWhatCmdExpects(t *testing.T) {
	script := `C:\Program Files\Zaynox\Zaynox-swap.bat`
	got := swapCmdLine(script)
	// the line carries the script and nothing else: its console output goes to a file
	// through the handles the child is given, never through a redirect here
	want := `cmd /c ""C:\Program Files\Zaynox\Zaynox-swap.bat""`
	if got != want {
		t.Fatalf("swap command line = %q, want %q", got, want)
	}
	if strings.Contains(got, `\"`) {
		t.Fatalf("the command line must never carry CRT-escaped quotes: %q", got)
	}
}
