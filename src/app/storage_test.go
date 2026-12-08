package app

import (
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPackViewRestoreAndSizes(t *testing.T) {
	g := testGW(t)
	os.MkdirAll(g.P.Logs(), 0o755)
	lp := filepath.Join(g.P.Logs(), "gateway-2020-01-01.jsonl")
	line := `{"time":"2026-12-01T10:00:00Z","requested":"auto","result":"ok","ms":812,"attempts":[{"provider":"openrouter","model":"deepseek","status":200}]}` + "\n"
	orig := strings.Repeat(line, 2000)
	os.WriteFile(lp, []byte(orig), 0o644)
	os.Chtimes(lp, time.Now().Add(-48*time.Hour), time.Now().Add(-48*time.Hour))
	today := filepath.Join(g.P.Logs(), "gateway-today.jsonl")
	os.WriteFile(today, []byte(line), 0o644)

	rep := g.PackOld(time.Hour)
	if rep.Files != 1 || len(rep.Errors) != 0 || rep.Packed*4 > rep.Orig {
		t.Fatalf("packed %d orig %d packed %d errs %v", rep.Files, rep.Orig, rep.Packed, rep.Errors)
	}
	if _, err := os.Stat(lp); !os.IsNotExist(err) {
		t.Fatal("original not removed")
	}
	if _, err := os.Stat(today); err != nil {
		t.Fatal("recent file must stay plain")
	}
	// viewer returns the exact original text
	rel := "data/logs/gateway-2020-01-01.jsonl.zst"
	r := localReq("GET", "http://127.0.0.1/api/store/view?path="+rel, nil)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 200 || w.Body.String() != orig {
		t.Fatalf("view %d len %d", w.Code, w.Body.Len())
	}
	// path traversal and secrets are refused
	for _, bad := range []string{"data/master.key", "../etc/passwd", "config/accounts.enc"} {
		r = localReq("GET", "http://127.0.0.1/api/store/view?path="+bad, nil)
		w = httptest.NewRecorder()
		g.Handler().ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatalf("%s allowed: %d", bad, w.Code)
		}
	}
	st := g.StorageStats()
	if st.PackedFiles != 1 || st.SavedBytes <= 0 {
		t.Fatalf("stats %+v", st)
	}
	// export gives readable copy
	r = localReq("POST", "http://127.0.0.1/api/store/export", nil)
	w = httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	b, err := os.ReadFile(filepath.Join(g.P.Data(), "readable-export", "data", "logs", "gateway-2020-01-01.jsonl"))
	if err != nil || !bytes.Equal(b, []byte(orig)) {
		t.Fatalf("export mismatch %v", err)
	}
}

func TestBackupRestoreFromPackedAndBinaryRefused(t *testing.T) {
	m := openTestStore(t, t.TempDir())
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte(strings.Repeat("hello ", 500)), 0o644)
	stamp, err := m.BackupBeforeWrite("p", dir, "a.txt")
	if err != nil {
		t.Fatal(err)
	}
	bp := filepath.Join(m.Root, "data", "backups", "p", stamp, "a.txt")
	if _, _, err := PackFile(bp); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("changed"), 0o644)
	if err := m.RestoreBackup("p", dir, "a.txt", stamp); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	if string(b) != strings.Repeat("hello ", 500) {
		t.Fatal("restore from packed backup wrong")
	}
	bin := filepath.Join(t.TempDir(), "x.dat")
	os.WriteFile(bin, []byte{0, 1, 2, 0xff, 0}, 0o644)
	if _, err := ReadReadable(bin, 100); err == nil {
		t.Fatal("binary must be refused")
	}
}
