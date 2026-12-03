package app

import (
	"strings"
	"testing"
)

func TestStreamCAutostartNonWindows(t *testing.T) {
	oldOS := scAutostartOS
	scAutostartOS = "linux"
	defer func() { scAutostartOS = oldOS }()
	ok, msg := scAutostartSet("/usr/bin/zaynox", true)
	if ok {
		t.Fatal("autostart must be a no-op outside windows")
	}
	if !strings.Contains(msg, "ويندوز") {
		t.Fatalf("message = %q", msg)
	}
	g := testGW(t)
	code, out := scGet(t, g, "/api/autostart")
	if code != 200 || out["supported"] != false {
		t.Fatalf("get: %d %v", code, out)
	}
}

func TestStreamCAutostartWindowsCommand(t *testing.T) {
	oldOS, oldExec := scAutostartOS, scAutostartExec
	scAutostartOS = "windows"
	var gotName string
	var gotArgs []string
	scAutostartExec = func(name string, args ...string) (string, error) {
		gotName, gotArgs = name, args
		return "", nil
	}
	defer func() { scAutostartOS, scAutostartExec = oldOS, oldExec }()

	ok, msg := scAutostartSet(`C:\Apps\zaynox.exe`, true)
	if !ok {
		t.Fatalf("expected success, msg = %q", msg)
	}
	if gotName != "reg" {
		t.Fatalf("ran %q", gotName)
	}
	joined := strings.Join(gotArgs, " ")
	if !strings.Contains(joined, "add") || !strings.Contains(joined, "Zaynox") || !strings.Contains(joined, `C:\Apps\zaynox.exe`) {
		t.Fatalf("args = %v", gotArgs)
	}
	ok, _ = scAutostartSet("", false)
	if !ok || !strings.Contains(strings.Join(gotArgs, " "), "delete") {
		t.Fatalf("off should delete the entry: %v", gotArgs)
	}
}
