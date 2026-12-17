package app

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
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
	wait, stuck, failed, gone := idx(":waitpid"), idx(":windowstuck"), idx(":windowstuckfailed"), idx(":pidgone")
	if !(wait < stuck && stuck < failed && failed < gone) {
		t.Fatalf("the wait, the stop, the give-up and the continue steps are out of order: %d %d %d %d", wait, stuck, failed, gone)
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
	// a window that never closes is stopped by the helper, then the swap carries on:
	// the program asked for it itself and its engine is already gone
	stop := strings.Join(lines[stuck:failed], "\n")
	for _, want := range []string{
		"the window did not exit after",
		"taskkill /PID %WINPID% /F",
		"window stop result",
		"goto pidgone",
	} {
		if !strings.Contains(stop, want) {
			t.Fatalf("the stop block must hold %q:\n%s", want, stop)
		}
	}
	if strings.Contains(stop, "exit /b") {
		t.Fatalf("the helper must carry on after stopping the window, not give up:\n%s", stop)
	}
	// only a kill that itself failed leaves the files alone
	block := strings.Join(lines[failed:gone], "\n")
	for _, want := range []string{"could not be stopped", "exit /b", swapLockPath(install)} {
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
	if failed > strings.Index(s, "backing up the current bundle") {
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

// The helper starts the new build to check it. That check is a plain boot, and the new
// build reads a fresh lock plus a live helper as a handoff: it would exit at its first
// line, the check would fail, and the helper would put the old build back for nothing.
// So the lock is cleared before the check, the probe marker says "you are being checked",
// and a lock is written again only in the rollback, cleared before the old build starts.
func TestHelperClearsTheLockBeforeCheckingTheNewBuild(t *testing.T) {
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
	lock := swapLockPath(install)
	shell := filepath.Join(install, "Zaynox.exe")
	write := "> \"" + lock + "\""
	del := "del \"" + lock + "\""
	start := "start \"\" \"" + shell + "\""

	// 1) the probe marker is set before the check starts, and the lock is still there
	copyIdx := strings.Index(s, "copying the exe last")
	startIdx := strings.Index(s, start)
	if copyIdx < 0 || startIdx < 0 || copyIdx > startIdx {
		t.Fatalf("the copy and the check are out of order (%d, %d):\n%s", copyIdx, startIdx, s)
	}
	check := s[copyIdx:startIdx]
	// the lock stays through the check now: the probe marker is what keeps the new build
	// from reading it as a handoff, and the lock is what keeps every other start out
	if !strings.Contains(check, "set "+swapProbeEnv+"=1") {
		t.Fatalf("the probe marker must be set before the new build starts:\n%s", check)
	}
	if strings.Contains(check, del) {
		t.Fatalf("the lock must not be cleared before the check:\n%s", check)
	}
	// it goes after the health check passes, and before the helper removes itself
	started := strings.Index(s, `start "" "`+shell+`"`)
	// z276: الفحص بقى «هل البورت بيرد النسخة الجديدة» بدل «فيه عملية اسمها Zaynox»
	health := strings.Index(s, "checking that port ")
	done := strings.Index(s, swapDoneMarker)
	cleared := strings.Index(s[done:], del)
	if !(started < health && health < done) || cleared < 0 {
		t.Fatalf("the lock must be cleared only after the health check (%d %d %d %d):\n%s", started, health, done, cleared, s)
	}
	if !strings.Contains(check, "set "+swapProbeEnv+"=1") {
		t.Fatalf("the new build must be told it is being checked, not handed the swap:\n%s", check)
	}
	// the lock is fresh right before the probe boots, not stale from the copy phase
	if last := strings.LastIndex(s[:startIdx], write); last < 0 || startIdx-last > 400 {
		t.Fatalf("the lock must be refreshed just before the probe starts:\n%s", s)
	}

	// 2) the rollback writes a lock again, restores, clears it, then starts the old build
	rb := strings.Index(s, ":rollback")
	gu := strings.Index(s, ":giveup")
	if rb < 0 || gu < 0 || rb > gu {
		t.Fatalf("the rollback block is missing:\n%s", s)
	}
	block := s[rb:gu]
	rw, rc, rd, rs := strings.Index(block, write), strings.Index(block, "robocopy"),
		strings.Index(block, del), strings.Index(block, start)
	if rw < 0 || rc < 0 || rd < 0 || rs < 0 {
		t.Fatalf("the rollback must write a lock, restore, clear the lock and start the old build:\n%s", block)
	}
	if !(rw < rc && rc < rd && rd < rs) {
		t.Fatalf("the rollback order must be lock, restore, clear, start (%d %d %d %d):\n%s", rw, rc, rd, rs, block)
	}
	if !strings.Contains(block, "set "+swapProbeEnv+"=\r\n") {
		t.Fatalf("the probe marker must be cleared before the old build starts, or it runs in probe mode:\n%s", block)
	}

	// 3) the copy that gave up also comes back without a fresh lock and without the marker
	fb := strings.Index(s, ":failed")
	if fb < 0 || fb > gu {
		t.Fatalf("the give-up block is missing:\n%s", s)
	}
	failed := s[fb:gu]
	if fd, fs := strings.Index(failed, del), strings.Index(failed, start); fd < 0 || fs < 0 || fd > fs {
		t.Fatalf("the old build must not come back to a fresh lock:\n%s", failed)
	}
	if !strings.Contains(failed, "set "+swapProbeEnv+"=\r\n") {
		t.Fatalf("the probe marker must be cleared on the failed copy too:\n%s", failed)
	}
}

// The copy replaces the log the running app was writing, and the handoff lines went with
// it twice. The helper keeps it next to the new one instead, dropping an older kept copy
// first so the rename cannot fail on it.
func TestHelperKeepsTheLiveLogBeforeCopyingTheNewFiles(t *testing.T) {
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
	if strings.Contains(s, swapKeepLogsSlot) {
		t.Fatalf("the log-keeping lines never made it into the script:\n%s", s)
	}
	live := filepath.Join(install, "zaynox-native.log")
	kept := filepath.Join(install, "zaynox-native.prev.log")
	del := "del /q \"" + kept + "\""
	ren := "ren \"" + live + "\" \"zaynox-native.prev.log\""
	copyStep := "copying the new files over the old ones"
	d, r, c := strings.Index(s, del), strings.Index(s, ren), strings.Index(s, copyStep)
	if d < 0 || r < 0 || c < 0 {
		t.Fatalf("the helper must drop the old kept log, rename the live one and then copy (%d %d %d):\n%s", d, r, c, s)
	}
	if !(d < r && r < c) {
		t.Fatalf("the order must be: drop the old kept log, rename the live log, then copy (%d %d %d):\n%s", d, r, c, s)
	}
	// the backup comes first, so .prev keeps the log under its real name
	if backup := strings.Index(s, "backing up the current bundle"); backup < 0 || backup > d {
		t.Fatalf("the backup must be taken before the log is renamed:\n%s", s)
	}
	// and only after the window is gone: renaming a log the app still holds fails on Windows
	if gone := strings.Index(s, ":pidgone"); gone < 0 || gone > d {
		t.Fatalf("the log is kept only after the window is gone:\n%s", s)
	}
	// the retry loop re-copies: the log must be kept once, before it, not on every attempt
	if again := strings.Index(s, ":copynew"); again < 0 || again < c {
		t.Fatalf("the log is kept before the copy loop, once:\n%s", s)
	}
}

// A locked file in the install folder makes xcopy carry on (/C) and report nothing, so the
// helper used to write "swap done" over a half-replaced install. The copy is judged by the
// staged bundle instead: the installed exe hash, then every staged file against what landed.
// Any difference goes back into the retry loop, which ends in the restore, never in "done".
func TestHelperJudgesTheCopyByTheStagedBundleNotByXcopy(t *testing.T) {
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
	lines := strings.Split(s, "\n")
	// xcopy keeps /C but is no longer the judge: no goto right after it
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "xcopy ") {
			if !strings.Contains(l, "/C") {
				t.Fatalf("xcopy must keep /C so one locked file does not stop the whole copy:\n%s", l)
			}
			if i+1 < len(lines) && strings.Contains(lines[i+1], "goto again") {
				t.Fatalf("xcopy's own errorlevel must not decide the copy:\n%s", lines[i+1])
			}
		}
	}
	// the check runs after the last file is written, and before anything is started
	check := strings.Index(s, "checking the copy against the staged bundle")
	lastCopy := strings.Index(s, "copying the exe last")
	startNew := strings.Index(s, "starting the new build")
	done := strings.Index(s, swapDoneMarker)
	if check < 0 || lastCopy < 0 || startNew < 0 || done < 0 {
		t.Fatalf("the copy check is missing (%d %d %d %d):\n%s", check, lastCopy, startNew, done, s)
	}
	if !(lastCopy < check && check < startNew && startNew < done) {
		t.Fatalf("the order must be copy, check, start, done (%d %d %d %d):\n%s", lastCopy, check, startNew, done, s)
	}
	// it is inside the retry loop, and its verdict is what sends a mismatch back into it
	loop, end := strings.Index(s, ":copynew"), strings.Index(s, ":killbe")
	verdict := strings.Index(s, `if not "%CHKRES%"=="OK" goto again`)
	if loop < 0 || end < 0 || !(loop < check && check < verdict && verdict < end) {
		t.Fatalf("the check and its verdict must sit inside the copy loop (%d %d %d):\n%s", loop, check, verdict, s)
	}
	if strings.Count(s, "goto again") != 1 {
		t.Fatalf("one verdict sends a mismatch back to the retry loop:\n%s", s)
	}
	// the check itself is a script the helper runs and then removes
	script, err := os.ReadFile(swapCheckScriptPath())
	if err != nil {
		t.Fatalf("the helper must write the check script: %v", err)
	}
	cs := string(script)
	for _, want := range []string{"SHA256]::Create()", "Get-ChildItem", "Test-Path", "staged files ", "wrong in the install"} {
		if !strings.Contains(cs, want) {
			t.Fatalf("the check script must hold %q:\n%s", want, cs)
		}
	}
	// a copy that never matches ends in the restore, so "swap done" is unreachable
	failed := s[strings.Index(s, ":failed"):strings.Index(s, ":giveup")]
	if !strings.Contains(failed, "robocopy \""+install+".prev\"") || !strings.Contains(failed, "swap failed after") {
		t.Fatalf("a copy that never matches must restore the backup and say it failed:\n%s", failed)
	}
}

// A hash nobody could read is not a match. The check once passed a file it could not read,
// and the helper then reported a swap that was not there.
func TestHelperTreatsAnUnreadableHashAsAMismatch(t *testing.T) {
	cs := swapCheckScript
	// no read without a null guard right after it
	guardFile := strings.Index(cs, "if (-not $h1 -or -not $h2)")
	guardExe := strings.Index(cs, "if (-not $a -or -not $b)")
	if guardFile < 0 || guardExe < 0 {
		t.Fatalf("both hash reads need a null guard:\n%s", cs)
	}
	if guardExe > strings.Index(cs, "if ($a -ne $b)") {
		t.Fatalf("the exe hash is compared before it is checked for a failed read:\n%s", cs)
	}
	if guardFile > strings.Index(cs, "if ($h1 -ne $h2)") {
		t.Fatalf("the file hash is compared before it is checked for a failed read:\n%s", cs)
	}
	// the guard counts the file as wrong and moves on, it never leaves the old value
	for _, want := range []string{
		"could not read the hash of ",
		"counting it as wrong",
		"$bad++",
		"the exe hash could not be read",
	} {
		if !strings.Contains(cs, want) {
			t.Fatalf("the check must hold %q:\n%s", want, cs)
		}
	}
	// a difference is named with both sizes, so the log shows what the owner measured
	if !strings.Contains(cs, "' bytes, install '") {
		t.Fatalf("a difference must print both sizes:\n%s", cs)
	}
	// and the verdict is the count, not the loop
	if !strings.Contains(cs, "if ($bad -gt 0) { Fail") {
		t.Fatalf("the check must fail on any wrong file:\n%s", cs)
	}
	// no cmdlet does the hashing: the host that ran the check had no Get-FileHash at all
	if strings.Contains(cs, "Get-FileHash -LiteralPath") {
		t.Fatalf("the hash must not depend on the Get-FileHash cmdlet:\n%s", cs)
	}
	for _, want := range []string{
		"[System.Security.Cryptography.SHA256]::Create()",
		"[System.IO.File]::Open",
		"$PSVersionTable.PSVersion",
		"Get-Command Get-FileHash",
	} {
		if !strings.Contains(cs, want) {
			t.Fatalf("the check must hold %q:\n%s", want, cs)
		}
	}
	// and it writes the verdict itself, so a check that dies cannot look like a pass
	for _, want := range []string{"$result", "'OK'", "'FAIL '", "[System.IO.File]::WriteAllText"} {
		if !strings.Contains(cs, want) {
			t.Fatalf("the check must write its own verdict (%q):\n%s", want, cs)
		}
	}
}

// The check once hung for fourteen minutes and said nothing. It now runs in its own process
// with a deadline: past 60 seconds it is stopped and the copy counts as failed.
func TestHelperStopsTheCopyCheckWhenItRunsTooLong(t *testing.T) {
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
	for _, want := range []string{
		"WaitForExit(60000)",                 // a hard 60 second cap on the whole check
		"Stop-Process -Id $p.Id -Force",      // and the process is really stopped
		"the copy check ran past 60 seconds", // with the reason written down
		`-File '+$q+$env:SWAPCHECK+$q`,       // the check runs as its own script
		`-RedirectStandardOutput $env:SWAPOUT`,
		`-RedirectStandardError $env:SWAPERR`,
		`if not "%CHKRES%"=="OK" goto again`, // the verdict is the result file
		`set /p CHKRES=<"%SWAPRESULT%"`,
		`if exist "%SWAPRESULT%" del /q "%SWAPRESULT%"`,
		`if exist "%SWAPOUT%" type "%SWAPOUT%"`,
		`if exist "%SWAPERR%" type "%SWAPERR%"`,
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("the copy check must hold %q:\n%s", want, s)
		}
	}
	// a missing result file is a failed copy: the verdict is never the process exit code
	if strings.Contains(s, "CHKRC") {
		t.Fatalf("the copy verdict must not depend on an exit code:\n%s", s)
	}
	if strings.Index(s, `set CHKRES=`) > strings.Index(s, `set /p CHKRES=`) {
		t.Fatalf("the result variable must be cleared before it is read:\n%s", s)
	}
}

// Every step has a limit, and the helper itself is watched: a step that hangs gets a reason
// in the log and a helper that stops making progress is stopped, never left silent.
func TestHelperHasATimeLimitOnEveryStepAndAWatchdog(t *testing.T) {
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
	for _, want := range []string{
		"GEQ 60",               // the window wait
		"%KBE% GEQ 3",          // z276: اللفة بره 3، وجواها سكربت القتل بيعمل 10 محاولات
		"Zaynox-swap-kill.ps1", // z276: القتل والفحص في سكربتات ليها حدودها جواها
		"Zaynox-swap-version.ps1",
		"/R:3 /W:1",              // robocopy retries are bounded
		"WaitForExit(60000)",     // the copy check
		`start "" /b powershell`, // the watchdog is started with the helper
		`-File "%SWAPWATCH%"`,    // and it is the watchdog script
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("the helper must hold %q:\n%s", want, s)
		}
	}
	// the lock is refreshed at every step boundary the watchdog reads
	lockWrites := strings.Count(s, `> "`+swapLockPath(install)+`"`)
	if lockWrites < 5 {
		t.Fatalf("the helper must refresh the lock at every step, found %d:\n%s", lockWrites, s)
	}
	for _, at := range []string{":waitpid", "copying the new files", ":copynew", "checking the copy against"} {
		if strings.Index(s, at) < 0 {
			t.Fatalf("missing step %q", at)
		}
	}
	// the watchdog: a limit, a reason in the log, the helper stopped, and its own way out
	ws, err := os.ReadFile(swapWatchScriptPath())
	if err != nil {
		t.Fatalf("the helper must write the watchdog script: %v", err)
	}
	w := string(ws)
	for _, want := range []string{
		"$limit = 180",
		"the helper made no progress for ",
		"Stop-Process -Id $h -Force",
		"if (-not (Test-Path -LiteralPath $bat)) { exit 0 }",
		"if ($helpers.Count -eq 0) { exit 0 }",
		"$started.AddSeconds($limit)",                         // never the first verdict: a grace period
		"if ($stale -lt 3) { continue }",                      // three stale readings in a row, not one
		"if ($busy) { $stale = 0; continue }",                 // a running check is progress, not a stall
		"if (-not (Test-Path -LiteralPath $lock)) { exit 0 }", // nothing to judge, do nothing
	} {
		if !strings.Contains(w, want) {
			t.Fatalf("the watchdog must hold %q:\n%s", want, w)
		}
	}
	// the watchdog's line is one the panel can say in Arabic
	if got := arabicSwapStep("Mon 12/08/2026 07:00:00.00 the helper made no progress for 180 seconds; stopping it"); got == "" || strings.Contains(got, "بدأ بس مكملش") {
		t.Fatalf("the stall line needs its own Arabic sentence, got %q", got)
	}
	// and both scripts are removed on every exit path
	for _, f := range []string{"SWAPCHECK", "SWAPWATCH", "SWAPOUT", "SWAPERR", "SWAPRESULT"} {
		if n := strings.Count(s, `del "%`+f+`%"`); n != 3 {
			t.Fatalf("%s must be removed on all three exit paths, found %d", f, n)
		}
	}
}

// PowerShell defines and calls a function without parentheses: "function Beat {" and "Beat".
// "Beat()" is a syntax error that killed the whole check script on a real run, so the helper
// never got a verdict and refused a good build six times. This catches that shape here.
func TestSwapScriptsCallFunctionsWithoutParentheses(t *testing.T) {
	install, _, _, _, _ := swapRig(t)
	if _, err := writeSwapScript(install, install+".new", filepath.Join(install, "_internal", "zaynox-backend.exe")); err != nil {
		t.Fatal(err)
	}
	def := regexp.MustCompile(`function\s+[A-Za-z_]\w*\s*\(\s*\)`)
	call := regexp.MustCompile(`(?m)(^|[{;])\s*[A-Za-z_]\w*\(\)\s*($|[};])`)
	for _, f := range []string{swapCheckScriptPath(), swapWatchScriptPath()} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		script := string(b)
		if m := def.FindString(script); m != "" {
			t.Fatalf("%s: a function is defined with empty parentheses (%q)", f, m)
		}
		if m := call.FindString(script); m != "" {
			t.Fatalf("%s: a function is called with empty parentheses (%q), which does not parse", f, m)
		}
	}
	// and an unexpected error still writes a verdict instead of leaving no result file
	if !strings.Contains(swapCheckScript, "trap {") || !strings.Contains(swapCheckScript, "'FAIL ' + $why") {
		t.Fatalf("the check needs a script-level trap that writes FAIL")
	}
}

// A copy that stopped half way used to say "the old build is running again" while the new
// files were the ones in place, so the owner sat on a version that was not there and the app
// saw no update. The give-up path now restores .prev and checks it before it claims anything.
func TestGiveUpRestoresTheBackupAndOnlyThenSaysTheOldBuildIsRunning(t *testing.T) {
	install, _, _, _, _ := swapRig(t)
	prev := install + ".prev"
	bat, err := writeSwapScript(install, install+".new", filepath.Join(install, "_internal", "zaynox-backend.exe"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(bat)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	shell := filepath.Join(install, "Zaynox.exe")
	restore := strings.Index(s, ":restoreprev")
	bad := strings.Index(s, ":restorebad")
	giveup := strings.Index(s, ":giveup")
	if restore < 0 || bad < 0 || giveup < 0 || !(restore < bad && bad < giveup) {
		t.Fatalf("the restore blocks are missing or out of order (%d %d %d):\n%s", restore, bad, giveup, s)
	}
	// every give-up path goes through the same restore, and none of them claims anything first
	for _, label := range []string{":failed", ":rollback"} {
		at := strings.Index(s, label)
		if at < 0 || at > restore {
			t.Fatalf("%s must come before the restore block:\n%s", label, s)
		}
		block := s[at:restore]
		if !strings.Contains(block, "goto restoreprev") {
			t.Fatalf("%s must hand over to the restore:\n%s", label, block)
		}
		if strings.Contains(block, "the old build is running") {
			t.Fatalf("%s claims the old build is running before any restore:\n%s", label, block)
		}
	}
	ok := s[restore:bad]
	for _, want := range []string{
		"robocopy \"" + prev + "\" \"" + install + "\"",
		".zaynox-version",
		`set "SWAPS=` + prev + `"`,
		"WaitForExit(60000)",
		`if not "%RESTRES%"=="OK" goto restorebad`,
		`start "" "` + shell + `"`,
		"the old build is running again",
		"the backup is back in place, checked against .prev",
	} {
		if !strings.Contains(ok, want) {
			t.Fatalf("the restore block must hold %q:\n%s", want, ok)
		}
	}
	// the claim comes after the check and after the start, never before
	verdict := strings.Index(ok, `if not "%RESTRES%"=="OK" goto restorebad`)
	start := strings.Index(ok, `start "" "`+shell+`"`)
	claim := strings.Index(ok, "the old build is running again")
	if !(verdict < start && start < claim) {
		t.Fatalf("the claim must come after the check and the start (%d %d %d):\n%s", verdict, start, claim, ok)
	}
	// a restore that fails says what is true, with the backup path
	badBlock := s[bad:giveup]
	for _, want := range []string{"could not be restored", prev} {
		if !strings.Contains(badBlock, want) {
			t.Fatalf("the failed restore must hold %q:\n%s", want, badBlock)
		}
	}
	if strings.Contains(badBlock, "is running again") {
		t.Fatalf("a failed restore must not claim the old build is running:\n%s", badBlock)
	}
}

// A probe build found a newer release and started an update of its own: two helpers worked on
// one install folder and left it with no window and no engine. A probe may look, never install.
func TestProbeBuildNeverStartsAnotherSwap(t *testing.T) {
	install, _, g, spawned, _ := swapRig(t)
	dir := install
	lock := swapLockPath(dir)
	os.WriteFile(lock, []byte("4321 Mon 12/08/2026"), 0o644)
	t.Setenv("COMPANYAPP_NO_AUTOUPDATE", "1")
	info := UpdateInfo{Available: true, Latest: "native-win-200"}
	g.mu.Lock()
	g.lastUpdate = info
	g.mu.Unlock()
	// the automatic pass may report the version, it must not stage or spawn anything
	if _, _ = g.autoUpdatePass(time.Time{}); *spawned != 0 {
		t.Fatalf("a probe build must never spawn a swap helper")
	}
	// and the manual path refuses instead of starting a second helper
	if err := g.ApplyUpdateNative(info, filepath.Join(install, "Zaynox.exe")); err == nil {
		t.Fatalf("a probe build must refuse to apply an update")
	}
	if *spawned != 0 {
		t.Fatalf("no helper may be spawned while the probe is checking")
	}
}

// Two helpers on one install folder is what killed a real install: the second swap refuses to
// start while the first one is still alive, and says why.
func TestSwapRefusesToStartWhileAnotherHelperIsAlive(t *testing.T) {
	install, _, g, spawned, _ := swapRig(t)
	os.WriteFile(swapLockPath(install), []byte("999 Mon 12/08/2026"), 0o644)
	info := UpdateInfo{Available: true, Latest: "native-win-201"}
	err := g.ApplyUpdateNative(info, filepath.Join(install, "Zaynox.exe"))
	if err == nil {
		t.Fatalf("a live helper's lock must stop a second swap")
	}
	if !strings.Contains(err.Error(), "مساعد تبديل") {
		t.Fatalf("the refusal must say why: %v", err)
	}
	if *spawned != 0 {
		t.Fatalf("no second helper may be spawned (%d)", *spawned)
	}
}
