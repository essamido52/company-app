package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func scWriteRunLog(t *testing.T, dir, name, ts, cmd, projDir string, exit string) {
	t.Helper()
	body := "# run " + ts + "\n# dir: " + projDir + "\n# command: " + cmd + "\n# exit: " + exit + "\n# duration: 10ms\n# ---- stdout ----\nok\n# ---- stderr ----\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestStreamCChangelogFromRunLogs(t *testing.T) {
	logDir := t.TempDir()
	scWriteRunLog(t, logDir, "run-20261203-090000-go.log", "2026-12-03T09:00:00Z", "go test ./...", "/root/projects/alpha", "0")
	scWriteRunLog(t, logDir, "run-20261203-100000-npm.log", "2026-12-03T10:00:00Z", "npm test", "/root/projects/beta", "2")
	entries := scChangelog(logDir, "", 10)
	if len(entries) != 2 {
		t.Fatalf("entries = %d: %+v", len(entries), entries)
	}
	if entries[0].Command != "npm test" || entries[0].Exit != 2 {
		t.Fatalf("newest first expected: %+v", entries[0])
	}
	md := scChangelogMarkdown(entries)
	if !strings.Contains(md, "## 2026-12-03") || !strings.Contains(md, "`npm test` (فشل بكود 2)") {
		t.Fatalf("markdown:\n%s", md)
	}
	alpha := scChangelog(logDir, "alpha", 10)
	if len(alpha) != 1 || alpha[0].Command != "go test ./..." {
		t.Fatalf("project filter = %+v", alpha)
	}
}

func TestStreamCChangelogEmpty(t *testing.T) {
	g := testGW(t)
	code, out := scGet(t, g, "/api/changelog")
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	if out["hint"] == nil {
		t.Fatalf("empty changelog should carry a hint: %v", out)
	}
	code, _ = scGet(t, g, "/api/changelog?project=bad%2Fname")
	if code != 400 {
		t.Fatalf("bad project should be refused, code = %d", code)
	}
}
