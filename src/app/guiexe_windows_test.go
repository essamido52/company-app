//go:build windows

package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The release backend is linked as a GUI-subsystem program (-H windowsgui). The
// updater reads "<exe> --version" from a pipe. This proves on a real Windows
// runner that such a program still writes to the pipe it was started with.
func TestWindowsGUIExeAnswersVersionOnAPipe(t *testing.T) {
	dir := t.TempDir()
	src := "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nfunc main() {\n\tif len(os.Args) > 1 && os.Args[1] == \"--version\" {\n\t\tfmt.Println(\"CompanyApp 9.9.9\")\n\t}\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "gui.exe")
	b := exec.Command("go", "build", "-ldflags", "-H windowsgui", "-o", out, "main.go")
	b.Dir, b.Env = dir, append(os.Environ(), "GO111MODULE=off")
	if msg, err := b.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, msg)
	}
	got, err := exec.Command(out, "--version").Output()
	if err != nil || !strings.Contains(string(got), "9.9.9") {
		t.Fatalf("a windowsgui exe gave no version on the pipe: out=%q err=%v", got, err)
	}
}
