package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPruneLogs(t *testing.T) {
	root := t.TempDir()
	p := Paths{Root: root}
	g := &Gateway{P: p}
	logs := p.Logs()
	os.MkdirAll(logs, 0o755)
	old := "gateway-" + time.Now().Add(-10*24*time.Hour).Format("2006-01-02") + ".jsonl"
	recent := "gateway-" + time.Now().Format("2006-01-02") + ".jsonl"
	os.WriteFile(filepath.Join(logs, old), []byte("x\n"), 0o644)
	os.WriteFile(filepath.Join(logs, recent), []byte("x\n"), 0o644)
	os.WriteFile(filepath.Join(logs, "other.txt"), []byte("keep me"), 0o644)
	big := strings.Repeat("line\n", 300*1024/5)
	os.WriteFile(filepath.Join(logs, "restart.log"), []byte(big), 0o644)

	g.pruneLogs()

	if _, err := os.Stat(filepath.Join(logs, old)); !os.IsNotExist(err) {
		t.Fatal("old gateway log must be deleted")
	}
	if _, err := os.Stat(filepath.Join(logs, recent)); err != nil {
		t.Fatal("recent gateway log must stay")
	}
	if _, err := os.Stat(filepath.Join(logs, "other.txt")); err != nil {
		t.Fatal("unrelated files must stay")
	}
	st, _ := os.Stat(filepath.Join(logs, "restart.log"))
	if st.Size() > 64*1024 {
		t.Fatalf("restart.log must be trimmed to its tail, got %d", st.Size())
	}
}

func TestKeepTailSmallFileUntouched(t *testing.T) {
	f := filepath.Join(t.TempDir(), "restart.log")
	os.WriteFile(f, []byte("short\n"), 0o644)
	keepTail(f, 256*1024, 64*1024)
	b, _ := os.ReadFile(f)
	if string(b) != "short\n" {
		t.Fatal("small file must not change")
	}
}
