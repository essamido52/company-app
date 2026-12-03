package app

// Helpers that keep tests independent of the host OS: the fake home folder is
// honoured on Windows too, and "a program that leaves a marker file" is the test
// binary itself instead of sh and touch.

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// setHome points every variable the OS uses for the home and config folders at dir.
func setHome(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("APPDATA", filepath.Join(dir, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(dir, "AppData", "Local"))
}

var mcpTouchCmd = os.Args[0]

// mcpTouchArgs makes the test binary create marker and exit (see TestMCPTouchHelper).
func mcpTouchArgs(marker string) []string {
	return []string{"-test.run=^TestMCPTouchHelper$", "--", marker}
}

func TestMCPTouchHelper(t *testing.T) {
	for i, a := range os.Args {
		if a == "--" && i+1 < len(os.Args) {
			_ = os.WriteFile(os.Args[i+1], []byte("ran"), 0o644)
			return
		}
	}
}

// systemFileOutsideHome is a file every machine has, outside any test home.
func systemFileOutsideHome() string {
	if runtime.GOOS == "windows" {
		root := os.Getenv("SystemRoot")
		if root == "" {
			root = `C:\Windows`
		}
		return filepath.Join(root, "win.ini")
	}
	return "/etc/passwd"
}

// exeName is the file name of a built program on this OS.
func exeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func TestUpdateTmpNameKeepsExeLast(t *testing.T) {
	for in, want := range map[string]string{"CompanyApp.exe": "CompanyApp.new.exe", "Zaynox.EXE": "Zaynox.new.EXE", "CompanyApp": "CompanyApp.new"} {
		if got := updateTmpName(in); got != want {
			t.Errorf("updateTmpName(%q) = %q, want %q", in, got, want)
		}
	}
}
