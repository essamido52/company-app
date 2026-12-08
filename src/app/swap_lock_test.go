package app

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"
)

func swapRig(t *testing.T) (string, string, *Gateway, *int, *int) {
	t.Helper()
	oldV := Version
	Version = "native-win-65"
	t.Cleanup(func() { Version = oldV })
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	install := filepath.Join(root, "Zaynox")
	os.MkdirAll(filepath.Join(install, "_internal"), 0o755)
	exe := filepath.Join(install, "_internal", "zaynox-backend.exe")
	os.WriteFile(exe, []byte("old"), 0o755)
	oldExe := exePathFn
	exePathFn = func() (string, error) { return exe, nil }
	t.Cleanup(func() { exePathFn = oldExe })
	os.MkdirAll(filepath.Join(install+".new", "_internal"), 0o755)
	os.WriteFile(filepath.Join(install+".new", "_internal", "zaynox-backend.exe"), []byte("new"), 0o755)
	os.WriteFile(filepath.Join(install+".new", stagedVersionFile), []byte("native-win-74"), 0o644)
	spawned, exits := 0, 0
	oldSpawn := spawnDetachedFn
	spawnDetachedFn = func(string) error { spawned++; return nil }
	t.Cleanup(func() { spawnDetachedFn = oldSpawn })
	oldExit := exitFn
	exitFn = func(int) { exits++ }
	t.Cleanup(func() { exitFn = oldExit })
	return install, exe, g, &spawned, &exits
}

// A helper that is already at work owns the swap: a restart two seconds later must not
// start a second attempt or use up one of the three.
func TestRetryWaitsWhileAHelperIsAtWork(t *testing.T) {
	install, _, g, spawned, _ := swapRig(t)
	os.WriteFile(swapLockPath(install), []byte("1234 Mon 12/07/2026"), 0o644)
	g.appliedVersion = ""
	g.reconcileInstall()
	if *spawned != 0 {
		t.Fatalf("no attempt may start while a helper holds the lock, spawns=%d", *spawned)
	}
	g.mu.Lock()
	tries := g.swapTries
	g.mu.Unlock()
	if tries != 0 {
		t.Fatalf("a skipped attempt must not be counted, tries=%d", tries)
	}
	// once the lock is stale (the helper died), the next start is free to try again
	old := time.Now().Add(-10 * time.Minute)
	os.Chtimes(swapLockPath(install), old, old)
	g.reconcileInstall()
	if *spawned != 1 {
		t.Fatalf("a stale lock must not block the retry, spawns=%d", *spawned)
	}
}

// Two attempts never sit closer than 30 seconds: the window comes back in a couple of
// seconds, and that used to burn all three attempts in six.
func TestRetryIsNotBurnedInSeconds(t *testing.T) {
	_, _, g, spawned, _ := swapRig(t)
	g.mu.Lock()
	g.lastApplyAt = time.Now().Add(-3 * time.Second)
	g.appliedVersion = ""
	g.mu.Unlock()
	g.reconcileInstall()
	if *spawned != 0 {
		t.Fatalf("an attempt three seconds after the last one must wait, spawns=%d", *spawned)
	}
	g.mu.Lock()
	g.lastApplyAt = time.Now().Add(-45 * time.Second)
	g.mu.Unlock()
	g.reconcileInstall()
	if *spawned != 1 {
		t.Fatalf("after the spacing an attempt must run, spawns=%d", *spawned)
	}
}

// The panel is Arabic: a raw helper step line must never reach it.
func TestSwapStepIsSaidInArabic(t *testing.T) {
	for _, line := range []string{
		"Mon 12/07/2026 22:45:30.22 swap helper started",
		"Mon 12/07/2026 22:45:30.22 waiting for the window to exit (window pid 1, engine pid 2)",
		"Mon 12/07/2026 22:45:30.22 copying the new files over the old ones",
		"Mon 12/07/2026 22:45:30.22 something nobody wrote yet",
	} {
		got := arabicSwapStep(line)
		if got == "" {
			t.Fatalf("no sentence for %q", line)
		}
		for _, r := range got {
			if unicode.Is(unicode.Latin, r) {
				t.Fatalf("the panel sentence still has Latin letters: %q -> %q", line, got)
			}
		}
	}
	if arabicSwapStep("Mon 12/07/2026 22:45:30.22 swap helper started") ==
		arabicSwapStep("Mon 12/07/2026 22:45:30.22 copying the new files over the old ones") {
		t.Fatalf("different steps must not read the same")
	}
}

// The helper holds a lock while it works, and never kills its own process tree.
func TestSwapHelperHoldsALockAndNeverKillsItsOwnTree(t *testing.T) {
	install, _, _, _, _ := swapRig(t)
	staging := install + ".new"
	bat, err := writeSwapScript(install, staging, filepath.Join(install, "_internal", "zaynox-backend.exe"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(bat)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, swapLockPath(install)) {
		t.Fatalf("the helper must write the lock file")
	}
	if strings.Contains(s, "/T /F") {
		t.Fatalf("a tree kill reaches the helper itself:\n%s", s)
	}
}

// The helper hangs on a pipe on a real machine: the script must not contain one at all.
func TestSwapScriptHasNoPipes(t *testing.T) {
	install, _, _, _, _ := swapRig(t)
	bat, err := writeSwapScript(install, install+".new", filepath.Join(install, "_internal", "zaynox-backend.exe"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(bat)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.Contains(line, "|") {
			t.Fatalf("the swap helper must not use a pipe, this line would hang:\n%s", line)
		}
	}
	// and the process questions are asked through PowerShell, which needs no pipe
	if !strings.Contains(string(b), "Get-Process -Id") {
		t.Fatalf("the helper must check processes without tasklist|find")
	}
}

// A helper that goes silent for more than 90 seconds is dead: its lock is cleared and the
// step it stopped at is written down, or the lock would block every later attempt.
func TestSilentHelperLockIsClearedAndTheStepRecorded(t *testing.T) {
	install, _, g, spawned, _ := swapRig(t)
	lock := swapLockPath(install)
	os.WriteFile(lock, []byte("1234 Mon 12/07/2026"), 0o644)
	old := time.Now().Add(-3 * time.Minute)
	os.Chtimes(lock, old, old)
	os.WriteFile(swapLogPath(install), []byte("swap helper started\r\ncopying the new files over the old ones\r\n"), 0o644)

	g.appliedVersion = ""
	g.reconcileInstall()
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Fatalf("a silent helper's lock must be cleared, stat err=%v", err)
	}
	log, _ := os.ReadFile(filepath.Join(g.P.Logs(), "update.log"))
	if !strings.Contains(string(log), "swap helper went silent") ||
		!strings.Contains(string(log), "copying the new files over the old ones") {
		t.Fatalf("the step it stopped at must be in the log: %s", log)
	}
	if *spawned != 1 {
		t.Fatalf("after clearing the dead lock an attempt must run, spawns=%d", *spawned)
	}
}

// lineWith reports whether any line of s holds every needle: a struct literal's fields are
// spread over lines, so the check is per line, not on the whole file.
func lineWith(s string, needles ...string) bool {
	for _, line := range strings.Split(s, "\n") {
		ok := true
		for _, n := range needles {
			if !strings.Contains(line, n) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// The helper must outlive the app that starts it. That is a Windows-only path, so it is
// checked at the level of the run code: the three flags that take it out of this process's
// console, process group and job object, cmd by full path, and a file for its output
// instead of a pipe that dies with the app.
func TestSwapHelperIsStartedDetachedAndWritesToAFile(t *testing.T) {
	spawnSrc := readSource(t, "proc_windows_swap.go")
	chainSrc := readSource(t, "swap_spawn.go")
	for _, want := range []struct{ why, needle string }{
		{"its own process group", "0x00000200"},
		{"no console of its own", "0x00000008"},
		{"out of the job object that kills the app's tree", "0x01000000"},
	} {
		if !strings.Contains(chainSrc, want.needle) {
			t.Fatalf("%s: %q is missing from the way the helper is started", want.why, want.needle)
		}
	}
	if !lineWith(spawnSrc, "HideWindow:", "true") {
		t.Fatalf("the helper must start without a console window")
	}
	if !strings.Contains(spawnSrc, "COMSPEC") || !strings.Contains(spawnSrc, `C:\Windows\System32\cmd.exe`) {
		t.Fatalf("cmd must be started by full path, not by whatever PATH holds")
	}
	if !strings.Contains(spawnSrc, "exec.Command(swapCmdExe())") {
		t.Fatalf("the start must use the resolved cmd path")
	}
	if !strings.Contains(spawnSrc, `.out.log`) || !strings.Contains(spawnSrc, "os.OpenFile(") {
		t.Fatalf("the helper's console output must go to a file of its own")
	}
	if !lineWith(spawnSrc, "c.Stdout", "c.Stderr", "out") {
		t.Fatalf("both streams must be the file handle, or stderr is lost with the app")
	}
	if strings.Contains(spawnSrc, "StdoutPipe") || strings.Contains(spawnSrc, "StderrPipe") {
		t.Fatalf("a pipe dies with this process and takes the helper's stderr with it")
	}
	// one start mechanism only: the handles on the file, never a redirect in the line too
	line := swapCmdLine(`C:\Program Files\Zaynox\Zaynox-swap.bat`)
	if !strings.HasPrefix(line, "cmd /c ") {
		t.Fatalf("the helper is a cmd script: %q", line)
	}
	if strings.Contains(line, "|") {
		t.Fatalf("the run line must have no pipe, it is what hung the helper: %q", line)
	}
	if strings.Contains(line, ">>") || strings.Contains(line, "2>&1") || strings.Contains(line, "%TEMP%") {
		t.Fatalf("the line must carry the script and nothing else: a redirect here broke the start: %q", line)
	}
}

// A refused start is the one failure with no trace on its own. Each flag set is tried and
// each refusal is written down with its literal error and its flags.
func TestSwapSpawnChainTriesEveryFlagSetAndRecordsEachRefusal(t *testing.T) {
	var tried []uint32
	var lines []string
	err := swapSpawnChain(
		func(f uint32) error { tried = append(tried, f); return errors.New("Access is denied.") },
		func(l string) { lines = append(lines, l) },
	)
	if err == nil {
		t.Fatalf("three refused starts must come back as an error")
	}
	if len(tried) != 3 {
		t.Fatalf("the helper must be started three ways before giving up, tried %d", len(tried))
	}
	// a job that forbids breakaway refuses the call, so the plain form goes first: with
	// breakaway first, every single start wrote an error line before the one that worked
	if tried[0]&swapFlagBreakawayFromJob != 0 {
		t.Fatalf("the plain start must come first, got 0x%x", tried[0])
	}
	if tried[1]&swapFlagBreakawayFromJob == 0 {
		t.Fatalf("breakaway must still be tried on the machines that allow it: %v", tried)
	}
	for _, f := range tried {
		if f&swapFlagDetachedProcess == 0 || f&swapFlagNewProcessGroup == 0 {
			t.Fatalf("every try must detach and get its own group, got 0x%x", f)
		}
	}
	if len(lines) != 3 {
		t.Fatalf("every refusal must be recorded, got %d lines: %v", len(lines), lines)
	}
	for i, l := range lines {
		if !strings.Contains(l, "Access is denied.") {
			t.Fatalf("the literal error must be in the line: %q", l)
		}
		if !strings.Contains(l, "0x"+strconv.FormatUint(uint64(tried[i]), 16)) {
			t.Fatalf("the flags must be in the line: %q", l)
		}
	}
	if !strings.Contains(err.Error(), "مش قادر أشغّل مساعد التبديل") || !strings.Contains(err.Error(), "Access is denied.") {
		t.Fatalf("the error the panel shows must say what happened: %q", err)
	}
}

// One start is enough: the chain stops at the first flag set that works, and a start that
// works writes nothing to the log.
func TestSwapSpawnChainStopsAtTheFirstStartThatWorks(t *testing.T) {
	calls := 0
	var lines []string
	err := swapSpawnChain(
		func(f uint32) error {
			calls++
			if calls == 1 {
				return errors.New("Access is denied.")
			}
			return nil
		},
		func(l string) { lines = append(lines, l) },
	)
	if err != nil {
		t.Fatalf("the second try works, so the chain must stop with no error: %v", err)
	}
	if calls != 2 || len(lines) != 1 {
		t.Fatalf("calls=%d lines=%d: one refusal, then a start", calls, len(lines))
	}
}

// A start that never works must not be retried on every boot: the bundle is dropped and
// the reason is on screen and in the log.
func TestRefusedStartIsSaidOnceAndNotRetriedEveryBoot(t *testing.T) {
	install, _, g, _, _ := swapRig(t)
	spawnDetachedFn = func(string) error {
		return errors.New("مش قادر أشغّل مساعد التبديل: Access is denied.")
	}
	ok, _ := g.retryStagedSwap()
	if ok {
		t.Fatalf("a refused start is not a handoff")
	}
	if _, err := os.Stat(install + ".new"); !os.IsNotExist(err) {
		t.Fatalf("the bundle must not stay staged for the next boot, stat err=%v", err)
	}
	g.mu.Lock()
	st := g.updState
	g.mu.Unlock()
	if !strings.Contains(st, "مش قادر أشغّل مساعد التبديل") {
		t.Fatalf("the screen must say it: %q", st)
	}
	log, _ := os.ReadFile(filepath.Join(g.P.Logs(), "update.log"))
	if !strings.Contains(string(log), "مش قادر أشغّل مساعد التبديل") {
		t.Fatalf("update.log must say it: %s", log)
	}
}

// readSource reads a file next to this test, so a check can look at code that only builds
// on another system.
func readSource(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The helper waited for the window AND the engine. On a real machine the engine outlived
// the window, so the swap never started: the window is the only thing worth waiting for,
// and a process that outlives it is stopped instead of waited for.
func TestHelperWaitsOnlyForTheWindowThenStopsTheEngine(t *testing.T) {
	install, _, _, _, _ := swapRig(t)
	bat, err := writeSwapScript(install, install+".new", filepath.Join(install, "_internal", "zaynox-backend.exe"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(bat)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	lines := strings.Split(s, "\n")
	idx := func(label string) int {
		for i, l := range lines {
			if strings.TrimSpace(l) == label {
				return i
			}
		}
		t.Fatalf("the script has no %s label", label)
		return -1
	}
	wait, stuck, gone := idx(":waitpid"), idx(":windowstuck"), idx(":pidgone")
	if !(wait < stuck && stuck < gone) {
		t.Fatalf("the wait, the give-up and the continue steps are out of order: %d %d %d", wait, stuck, gone)
	}
	loop := strings.Join(lines[wait:stuck], "\n")
	// one process question in the loop, and it is the window
	if n := strings.Count(loop, "Get-Process -Id"); n != 1 || !strings.Contains(loop, "%WINPID%") {
		t.Fatalf("the wait loop must ask about the window only:\n%s", loop)
	}
	if !strings.Contains(loop, "GEQ 60") {
		t.Fatalf("the window gets 60 seconds, not minutes:\n%s", loop)
	}
	if strings.Contains(s, "GEQ 240") {
		t.Fatalf("the old four-minute wait is still there")
	}
	// the lock is refreshed while waiting, or a slow close looks like a dead helper
	if !strings.Contains(loop, swapLockPath(install)) {
		t.Fatalf("the lock must be refreshed inside the wait loop:\n%s", loop)
	}
	// a window that never closes: say it, touch nothing, get out
	block := strings.Join(lines[stuck:gone], "\n")
	for _, want := range []string{"did not close", "exit /b", swapLockPath(install)} {
		if !strings.Contains(block, want) {
			t.Fatalf("the give-up block must hold %q:\n%s", want, block)
		}
	}
	for _, forbidden := range []string{"robocopy", "xcopy", "copy /Y", "backing up"} {
		if strings.Contains(block, forbidden) {
			t.Fatalf("the give-up block must touch no files, it has %q:\n%s", forbidden, block)
		}
	}
	// and before any file is touched, the give-up step sits above the backup
	if stuck > strings.Index(s, "backing up the current bundle") {
		t.Fatalf("the give-up step must come before the backup")
	}
	// once the window is gone, a live engine is stopped here, not waited for
	rest := strings.Join(lines[gone:], "\n")
	if !strings.Contains(rest, "engine still running") || !strings.Contains(rest, "taskkill /PID") {
		t.Fatalf("a live engine must be stopped after the window:\n%s", rest)
	}
}

// The app once told the owner the swap failed while the helper was still legitimately
// waiting for the window. The verdict now comes from the helper's own log, and only after
// its window (60s) plus a margin.
func TestSwapVerdictWaitsForTheHelperAndReadsItsLog(t *testing.T) {
	install, _, g, _, _ := swapRig(t)
	exe := filepath.Join(install, "Zaynox.exe")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	oldExe := exePathFn
	exePathFn = func() (string, error) { return exe, nil }
	t.Cleanup(func() { exePathFn = oldExe })

	rechecks := 0
	oldAfter := afterFn
	afterFn = func(d time.Duration, f func()) *time.Timer {
		rechecks++
		return time.NewTimer(time.Hour)
	}
	t.Cleanup(func() { afterFn = oldAfter })

	logPath := swapLogPath(install)
	waiting := "Mon 12/08/2026 04:00:00.00 swap helper started\r\n" +
		"Mon 12/08/2026 04:00:00.10 waiting for the window to exit (window pid 1, engine pid 2)\r\n"
	if err := os.WriteFile(logPath, []byte(waiting), 0o644); err != nil {
		t.Fatal(err)
	}
	// a helper at work holds a fresh lock: no verdict, nothing said on screen
	os.WriteFile(swapLockPath(install), []byte("2 Mon 12/08/2026 04:00:10"), 0o644)
	g.surfaceSwapFailure()
	g.mu.Lock()
	st := g.updState
	g.mu.Unlock()
	if st != "" {
		t.Fatalf("a helper that is still waiting must not be reported as a failure: %q", st)
	}
	if rechecks == 0 {
		t.Fatalf("the verdict must be asked for again instead of guessed now")
	}
	log, _ := os.ReadFile(filepath.Join(g.P.Logs(), "update.log"))
	if !strings.Contains(string(log), "still at work") {
		t.Fatalf("the log must say the helper is still at work: %s", log)
	}

	// the helper is gone and its log is older than its own window: now it is a failure
	os.Remove(swapLockPath(install))
	old := time.Now().Add(-5 * time.Minute)
	os.Chtimes(logPath, old, old)
	g.surfaceSwapFailure()
	g.mu.Lock()
	st = g.updState
	g.mu.Unlock()
	if !strings.Contains(st, "التحديث اللي فات مكملش") {
		t.Fatalf("a helper that died without a verdict must be reported: %q", st)
	}

	// a log whose last line is the helper's own verdict is read, not guessed
	g.setUpdateState("")
	os.WriteFile(logPath, []byte(waiting+swapDoneMarker+" 66\r\n"), 0o644)
	os.Chtimes(logPath, old, old)
	g.surfaceSwapFailure()
	g.mu.Lock()
	st = g.updState
	g.mu.Unlock()
	if st != "" {
		t.Fatalf("a finished swap must never be reported as a failure: %q", st)
	}
	if _, err := os.Stat(logPath + ".1"); err != nil {
		t.Fatalf("a finished swap archives its log: %v", err)
	}
}
