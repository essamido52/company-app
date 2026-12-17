package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStreamCGitMilestoneCommit(t *testing.T) {
	if !scGitReady() {
		t.Skip("ENV-SKIP: git مش متسطب في البيئة دي")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("first\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := scMilestoneCommit(dir, "الخطوة الأولى", "الهيكل خلص")
	if !res.Committed || res.Hash == "" {
		t.Fatalf("expected a commit, got %+v", res)
	}
	logs, err := GitLog(dir, 5)
	if err != nil || len(logs) == 0 {
		t.Fatalf("git log: %v %v", logs, err)
	}
	if !strings.Contains(strings.Join(logs, "\n"), "نقطة خطة خلصت") {
		t.Fatalf("commit message not in log: %v", logs)
	}
	again := scMilestoneCommit(dir, "الخطوة التانية", "")
	if again.Committed {
		t.Fatal("a clean tree should not create an empty commit")
	}
	if again.Hint == "" {
		t.Fatal("expected a neutral hint when there is nothing to commit")
	}
}

func TestStreamCGitMissingIsNeutral(t *testing.T) {
	old := scGitLookPath
	scGitLookPath = func(string) (string, error) { return "", errors.New("no git") }
	defer func() { scGitLookPath = old }()
	res := scMilestoneCommit(t.TempDir(), "خطوة", "")
	if res.Committed || res.Hash != "" {
		t.Fatalf("no commit without git: %+v", res)
	}
	if !strings.Contains(res.Hint, "git مش متسطب") {
		t.Fatalf("hint = %q", res.Hint)
	}
	if scGitReady() {
		t.Fatal("scGitReady should follow the injected lookup")
	}
}

func TestStreamCGitMessage(t *testing.T) {
	msg := scMilestoneMessage("  ", "")
	if !strings.Contains(msg, "نقطة خطة خلصت") {
		t.Fatalf("msg = %q", msg)
	}
	long := strings.Repeat("x", 200)
	msg = scMilestoneMessage("م", long)
	if len([]rune(msg)) > 200 {
		t.Fatalf("message not shortened: %d runes", len([]rune(msg)))
	}
}
