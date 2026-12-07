package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	if strings.Contains(line, "اتثبت") || !strings.Contains(line, "بيحاول") {
		t.Fatalf("the panel must say it is trying again, not that it installed: %q", line)
	}
	if tries != 1 {
		t.Fatalf("the attempt counter must move, got %d", tries)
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
	os.MkdirAll(staging, 0o755)
	os.WriteFile(filepath.Join(staging, stagedVersionFile), []byte("native-win-74"), 0o644)
	spawned := 0
	oldSpawn := spawnDetachedFn
	spawnDetachedFn = func(string) error { spawned++; return nil }
	defer func() { spawnDetachedFn = oldSpawn }()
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

	g.appliedVersion = "0.12.74"
	g.reconcileInstall()
	if spawned != 0 {
		t.Fatalf("an equal version must not be swapped again, spawns=%d", spawned)
	}
}
