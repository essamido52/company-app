package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A staged bundle that never got swapped in must not be lost: the next start tries again
// on its own, and after three tries it stops and says so instead of looping forever.
func TestStagedSwapIsRetriedOnStart(t *testing.T) {
	oldV := Version
	Version = "0.12.65"
	defer func() { Version = oldV }()

	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	install := filepath.Join(root, "Zaynox")
	binDir := filepath.Join(install, "_internal")
	os.MkdirAll(binDir, 0o755)
	exe := filepath.Join(binDir, "zaynox-backend.exe")
	os.WriteFile(exe, []byte("old"), 0o755)
	oldExe := exePathFn
	exePathFn = func() (string, error) { return exe, nil }
	defer func() { exePathFn = oldExe }()

	// a newer bundle is sitting staged next to the install
	staging := install + ".new"
	os.MkdirAll(filepath.Join(staging, "_internal"), 0o755)
	os.WriteFile(filepath.Join(staging, "_internal", "zaynox-backend.exe"), []byte("new"), 0o755)
	os.WriteFile(filepath.Join(staging, stagedVersionFile), []byte("0.12.74"), 0o644)

	var spawned []string
	oldSpawn := spawnDetachedFn
	spawnDetachedFn = func(script string) error { spawned = append(spawned, script); return nil }
	defer func() { spawnDetachedFn = oldSpawn }()
	exits := 0
	oldExit := exitFn
	exitFn = func(code int) { exits++ }
	defer func() { exitFn = oldExit }()

	g.appliedVersion = "0.12.74"
	g.reconcileInstall()
	if len(spawned) != 1 {
		t.Fatalf("the staged bundle must be retried on start, spawns=%d", len(spawned))
	}
	if _, err := os.Stat(spawned[0]); err != nil {
		t.Fatalf("the retry must write a real helper script: %v", err)
	}
	g.mu.Lock()
	line, tries := g.lastApply, g.swapTries
	g.mu.Unlock()
	if strings.Contains(line, "اتثبت") || !strings.Contains(line, "بيعيد التبديل") {
		t.Fatalf("the panel must say it is swapping again, not that it installed: %q", line)
	}
	if tries != 1 {
		t.Fatalf("the attempt counter must move, got %d", tries)
	}
	// the retry must hand the process over exactly like the first hand-off does
	if exits != 1 {
		t.Fatalf("a retry must close the app so the helper can replace the files, exits=%d", exits)
	}
	g.mu.Lock()
	applied := g.appliedVersion
	g.mu.Unlock()
	if applied != "0.12.74" {
		t.Fatalf("the retry must record the hand-off it made, got %q", applied)
	}

	// after three attempts it stops retrying and reports the honest failure
	g.mu.Lock()
	g.swapTries = 3
	g.appliedVersion = "0.12.74"
	g.mu.Unlock()
	g.reconcileInstall()
	if len(spawned) != 1 {
		t.Fatalf("a fourth attempt must not start, spawns=%d", len(spawned))
	}
	g.mu.Lock()
	line = g.lastApply
	g.mu.Unlock()
	if !strings.Contains(line, "فشل التبديل") {
		t.Fatalf("after the last attempt the panel must say the swap failed: %q", line)
	}
}

// A label-style version must be retried too: the real tags are native-win-65/74, not semver.
func TestStagedSwapRetriesWithLabelVersions(t *testing.T) {
	oldV := Version
	Version = "native-win-65"
	defer func() { Version = oldV }()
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
	defer func() { exePathFn = oldExe }()
	staging := install + ".new"
	os.MkdirAll(filepath.Join(staging, "_internal"), 0o755)
	os.WriteFile(filepath.Join(staging, "_internal", "zaynox-backend.exe"), []byte("new"), 0o755)
	os.WriteFile(filepath.Join(staging, stagedVersionFile), []byte("native-win-74"), 0o644)
	spawned := 0
	oldSpawn := spawnDetachedFn
	spawnDetachedFn = func(string) error { spawned++; return nil }
	defer func() { spawnDetachedFn = oldSpawn }()
	oldExit := exitFn
	exitFn = func(int) {}
	defer func() { exitFn = oldExit }()
	g.appliedVersion = "native-win-74"
	g.reconcileInstall()
	if spawned != 1 {
		t.Fatalf("a label version must be retried, spawns=%d", spawned)
	}
}

// An older (or same) staged bundle is not a reason to touch anything.
func TestStaleStagingIsNotRetried(t *testing.T) {
	oldV := Version
	Version = "0.12.74"
	defer func() { Version = oldV }()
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
	defer func() { exePathFn = oldExe }()

	staging := install + ".new"
	os.MkdirAll(staging, 0o755)
	os.WriteFile(filepath.Join(staging, stagedVersionFile), []byte("0.12.74"), 0o644)

	spawned := 0
	oldSpawn := spawnDetachedFn
	spawnDetachedFn = func(string) error { spawned++; return nil }
	defer func() { spawnDetachedFn = oldSpawn }()
	oldExit := exitFn
	exitFn = func(int) {}
	defer func() { exitFn = oldExit }()

	g.appliedVersion = "0.12.74"
	g.reconcileInstall()
	if spawned != 0 {
		t.Fatalf("an equal version must not be swapped again, spawns=%d", spawned)
	}
}

// The swap must be retried on a start that has no hand-off recorded: a fresh install,
// cleared state, or a swap that failed before the flag was written. Before, an empty
// appliedVersion returned immediately and the finished bundle was never tried again.
func TestStagedSwapRetriedWithoutHandoffFlag(t *testing.T) {
	oldV := Version
	Version = "native-win-65"
	defer func() { Version = oldV }()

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
	defer func() { exePathFn = oldExe }()
	var spawned []string
	oldSpawn := spawnDetachedFn
	spawnDetachedFn = func(script string) error { spawned = append(spawned, script); return nil }
	defer func() { spawnDetachedFn = oldSpawn }()
	exits := 0
	oldExit := exitFn
	exitFn = func(code int) { exits++ }
	defer func() { exitFn = oldExit }()

	// (أ) staged bundle with a different label and no hand-off flag at all
	staging := install + ".new"
	os.MkdirAll(filepath.Join(staging, "_internal"), 0o755)
	os.WriteFile(filepath.Join(staging, "_internal", "zaynox-backend.exe"), []byte("new"), 0o755)
	os.WriteFile(filepath.Join(staging, stagedVersionFile), []byte("native-win-74"), 0o644)
	g.appliedVersion = ""
	g.reconcileInstall()
	if len(spawned) != 1 {
		t.Fatalf("a staged bundle must be tried even without the hand-off flag, spawns=%d", len(spawned))
	}
	g.mu.Lock()
	tries, line := g.swapTries, g.lastApply
	g.mu.Unlock()
	if tries != 1 || !strings.Contains(line, "بيعيد التبديل") {
		t.Fatalf("the attempt must be recorded: tries=%d line=%q", tries, line)
	}
	if exits != 1 {
		t.Fatalf("the retry must close the app so the helper can replace the files, exits=%d", exits)
	}

	// (ب) a broken bundle (no exe inside) is ignored and removed, no helper is started
	// (past the spacing gate, so the bundle itself is what is being judged)
	g.mu.Lock()
	g.lastApplyAt = time.Now().Add(-2 * time.Minute)
	g.mu.Unlock()
	os.RemoveAll(staging)
	os.MkdirAll(filepath.Join(staging, "_internal"), 0o755)
	os.WriteFile(filepath.Join(staging, stagedVersionFile), []byte("native-win-80"), 0o644)
	before := len(spawned)
	g.appliedVersion = ""
	g.reconcileInstall()
	if len(spawned) != before {
		t.Fatalf("a bundle without the exe must not start a helper, spawns=%d", len(spawned))
	}
	if _, err := os.Stat(staging); !os.IsNotExist(err) {
		t.Fatalf("a broken staged bundle must be removed, stat err=%v", err)
	}

	// (ج) after three attempts it stops, says so, and does not try again in this session
	os.MkdirAll(filepath.Join(staging, "_internal"), 0o755)
	os.WriteFile(filepath.Join(staging, "_internal", "zaynox-backend.exe"), []byte("new"), 0o755)
	os.WriteFile(filepath.Join(staging, stagedVersionFile), []byte("native-win-80"), 0o644)
	g.mu.Lock()
	g.swapTries = 3
	g.appliedVersion = ""
	g.lastApplyAt = time.Now().Add(-2 * time.Minute)
	g.mu.Unlock()
	before = len(spawned)
	g.reconcileInstall()
	if len(spawned) != before {
		t.Fatalf("no attempt is allowed past the cap, spawns=%d", len(spawned))
	}
	g.appliedVersion = "native-win-80"
	g.reconcileInstall()
	if len(spawned) != before {
		t.Fatalf("still no attempt past the cap, spawns=%d", len(spawned))
	}
	g.mu.Lock()
	line = g.lastApply
	g.mu.Unlock()
	if !strings.Contains(line, "فشل التبديل") {
		t.Fatalf("after the cap the panel must say the swap failed plainly: %q", line)
	}
}

// A complete staged bundle without a version label must still be tried: the bundle is the
// evidence, and refusing to look at it because a small label file is missing is exactly
// the "zero attempts" the Windows swap test hit.
func TestStagedBundleWithoutLabelIsTried(t *testing.T) {
	oldV := Version
	Version = "native-win-65"
	defer func() { Version = oldV }()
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
	defer func() { exePathFn = oldExe }()
	staging := install + ".new"
	os.MkdirAll(filepath.Join(staging, "_internal"), 0o755)
	os.WriteFile(filepath.Join(staging, "_internal", "zaynox-backend.exe"), []byte("new"), 0o755)
	spawned := 0
	oldSpawn := spawnDetachedFn
	spawnDetachedFn = func(string) error { spawned++; return nil }
	defer func() { spawnDetachedFn = oldSpawn }()
	oldExit := exitFn
	exitFn = func(int) {}
	defer func() { exitFn = oldExit }()

	g.appliedVersion = ""
	g.reconcileInstall()
	if spawned != 1 {
		t.Fatalf("a complete bundle without a label must be tried, spawns=%d", spawned)
	}
}
