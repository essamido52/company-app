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
