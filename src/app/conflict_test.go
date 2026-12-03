package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConflictCheckAllowsUnchangedFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "main.go")
	os.WriteFile(p, []byte("package main\n"), 0o644)
	base := conflictSnapshot(dir)
	changed, why := conflictCheck(base, dir, "main.go")
	if changed {
		t.Fatalf("unchanged file must be writable, got %q", why)
	}
}

func TestConflictCheckBlocksExternalEdit(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "main.go")
	os.WriteFile(p, []byte("package main\n"), 0o644)
	base := conflictSnapshot(dir)
	os.WriteFile(p, []byte("package main // edit made by hand\n"), 0o644)
	changed, why := conflictCheck(base, dir, "main.go")
	if !changed || why == "" {
		t.Fatal("an edit made outside the run must block the write")
	}
}

func TestConflictCheckBlocksFileCreatedOutside(t *testing.T) {
	dir := t.TempDir()
	base := conflictSnapshot(dir)
	os.WriteFile(filepath.Join(dir, "new.go"), []byte("package x\n"), 0o644)
	changed, why := conflictCheck(base, dir, "new.go")
	if !changed || why == "" {
		t.Fatal("a file created outside the run must not be silently overwritten")
	}
}

func TestConflictCheckAllowsCreatingNewFile(t *testing.T) {
	dir := t.TempDir()
	base := conflictSnapshot(dir)
	changed, _ := conflictCheck(base, dir, "brand/new.go")
	if changed {
		t.Fatal("writing a path that does not exist on disk is safe")
	}
}

func TestConflictCheckOurOwnWriteBecomesBaseline(t *testing.T) {
	dir := t.TempDir()
	base := conflictSnapshot(dir)
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	base["a.txt"] = fileFingerprint(p)
	if changed, why := conflictCheck(base, dir, "a.txt"); changed {
		t.Fatalf("our own write must not be reported as a conflict: %q", why)
	}
}

func TestConflictSnapshotSkipsGitDir(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".git"), 0o755)
	os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("x"), 0o644)
	base := conflictSnapshot(dir)
	if _, ok := base[".git/HEAD"]; ok {
		t.Fatal(".git must not be part of the snapshot")
	}
	if _, ok := base["keep.txt"]; !ok {
		t.Fatal("normal project files must be in the snapshot")
	}
}
