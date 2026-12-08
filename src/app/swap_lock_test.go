package app

import (
	"os"
	"path/filepath"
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
// console, process group and job object, and a file for its output instead of a pipe that
// dies with the app.
func TestSwapHelperIsStartedDetachedAndWritesToAFile(t *testing.T) {
	b, err := os.ReadFile("proc_windows_swap.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []struct{ why, needle string }{
		{"its own process group", "0x00000200"},
		{"no console window", "0x00000008"},
		{"out of the job object that kills the app's tree", "0x01000000"},
		{"a window-less start", "HideWindow:"},
	} {
		if !strings.Contains(s, want.needle) {
			t.Fatalf("%s: %q is missing from the way the helper is started", want.why, want.needle)
		}
	}
	if !lineWith(s, "HideWindow:", "true") {
		t.Fatalf("the helper must start without a console window")
	}
	if !lineWith(s, "detachedProcess", "newProcessGroup", "breakawayFromJob") {
		t.Fatalf("the three flags must be used together, not one of them")
	}
	if !strings.Contains(s, `.out.log`) || !strings.Contains(s, "os.OpenFile(") {
		t.Fatalf("the helper's console output must go to a file of its own")
	}
	if !lineWith(s, "c.Stdout", "c.Stderr", "out") {
		t.Fatalf("both streams must be the file handle, or stderr is lost with the app")
	}
	if strings.Contains(s, "StdoutPipe") || strings.Contains(s, "StderrPipe") {
		t.Fatalf("a pipe dies with this process and takes the helper's stderr with it")
	}
	line := swapCmdLine(`C:\Program Files\Zaynox\Zaynox-swap.bat`)
	if !strings.HasPrefix(line, "cmd /c ") {
		t.Fatalf("the helper is a cmd script: %q", line)
	}
	if strings.Contains(line, "|") {
		t.Fatalf("the run line must have no pipe, it is what hung the helper: %q", line)
	}
	if !strings.Contains(line, ">>") || !strings.Contains(line, "2>&1") {
		t.Fatalf("its stderr must be captured too: %q", line)
	}
}
