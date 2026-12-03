package app

// Helpers that keep tests independent of the host OS: the fake home folder is
// honoured on Windows too, and "a program that leaves a marker file" is the test
// binary itself instead of sh and touch.

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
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

// startTestProcess starts a built program and owns its end: the cleanup kills it and
// every restart of it, waits for it to exit and for the OS to let go of the exe file,
// before the temp folder is removed (Windows refuses to delete a running exe).
// The returned channel closes when the first process has exited.
func startTestProcess(t *testing.T, exe, dir string, env []string, extra ...func(*exec.Cmd)) (*exec.Cmd, <-chan struct{}) {
	t.Helper()
	cmd := exec.Command(exe)
	cmd.Dir, cmd.Env = dir, env
	for _, f := range extra {
		f(cmd)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	t.Cleanup(func() {
		killByExe(exe)
		_ = cmd.Process.Kill()
		select {
		case <-exited:
		case <-time.After(15 * time.Second):
			t.Logf("process %d did not exit after kill", cmd.Process.Pid)
		}
		// an exe is free once it can be opened for writing (or is gone); the updater's
		// backup (<name>.prev.exe) is the image the old process ran from
		ext := filepath.Ext(exe)
		for _, p := range []string{exe, strings.TrimSuffix(exe, ext) + ".prev" + ext} {
			free := false
			for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
				f, err := os.OpenFile(p, os.O_WRONLY, 0)
				if err == nil {
					f.Close()
					free = true
					break
				}
				if os.IsNotExist(err) {
					free = true
					break
				}
			}
			if !free {
				t.Logf("%s is still locked after the kill", p)
			}
		}
	})
	return cmd, exited
}

var fakeExeCache sync.Map

var fakeVersionRe = regexp.MustCompile(`(?s)^#!/bin/sh\necho (\S+) (\S+)`)

// fakeProgramBytes is the "downloaded binary" of an update test. On Unix a small
// shell script is a real program. Windows cannot run one, so there the same script
// text is turned into a real exe that prints the same --version line; text that is
// not a script (garbage on purpose) stays as it is.
func fakeProgramBytes(t *testing.T, script string) []byte {
	t.Helper()
	m := fakeVersionRe.FindStringSubmatch(script)
	if (runtime.GOOS != "windows" && os.Getenv("ZAYNOX_FAKE_EXE") == "") || m == nil {
		return []byte(script)
	}
	line := m[1] + " " + m[2]
	if b, ok := fakeExeCache.Load(line); ok {
		return b.([]byte)
	}
	dir := t.TempDir()
	src := "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nfunc main() {\n\tif len(os.Args) > 1 && os.Args[1] == \"--version\" {\n\t\tfmt.Println(\"" + line + "\")\n\t\treturn\n\t}\n\tos.Exit(1)\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "fake.exe")
	cmd := exec.Command("go", "build", "-o", out, "main.go")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GO111MODULE=off")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake program: %v %s", err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	fakeExeCache.Store(line, b)
	return b
}
