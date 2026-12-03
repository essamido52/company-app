package app

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestStreamCRunLogGuards(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"rm", nil},
		{"/bin/sh", nil},
		{"go", []string{"version; rm -rf /"}},
		{"node", []string{"-e", "x | y"}},
		{"npm", []string{"run", "build && whoami"}},
		{"", nil},
	}
	for _, c := range cases {
		if err := scCheckCommand(c.name, c.args); err == nil {
			t.Fatalf("command %q %v should be refused", c.name, c.args)
		}
	}
	if err := scCheckCommand("go", []string{"test", "./..."}); err != nil {
		t.Fatalf("a plain go test was refused: %v", err)
	}
}

func TestStreamCRunLogCapturesOutput(t *testing.T) {
	if err := scCheckCommand("go", []string{"version"}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	logDir := t.TempDir()
	res, err := scRunLogged(context.Background(), dir, logDir, 30*time.Second, "go", []string{"version"})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if res.Exit != 0 {
		t.Fatalf("exit = %d, message = %s", res.Exit, res.Message)
	}
	if res.LogPath == "" {
		t.Fatal("no log file path")
	}
	body := scRead(t, res.LogPath)
	if !strings.Contains(body, "# command: go version") {
		t.Fatalf("log header missing the command:\n%s", body)
	}
	if !strings.Contains(body, "# ---- stdout ----") || !strings.Contains(body, "# ---- stderr ----") {
		t.Fatalf("log does not separate stdout and stderr:\n%s", body)
	}
	if !strings.Contains(body, "go version go") {
		t.Fatalf("log does not hold the real output:\n%s", body)
	}
}

func TestStreamCRunLogsHandler(t *testing.T) {
	g := testGW(t)
	code, out := scGet(t, g, "/api/run/logs")
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	if _, ok := out["logs"]; !ok {
		t.Fatalf("no logs key: %v", out)
	}
}
