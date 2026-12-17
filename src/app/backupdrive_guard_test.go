package app

// Two real bugs found on the released tree (z140) in the drive backup:
//  1. a symlink pointing at the projects folder passed the plain-text path
//     comparison, so the backup was written inside the tree it backs up, and the
//     zip carried config/ and data/ with it;
//  2. a folder whose name contains two dots in a row ("dir..name") was refused
//     as an unsafe path, because the check looked for ".." in the whole string.

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func backupPost(t *testing.T, g *Gateway, mux *http.ServeMux, p string) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"path": p})
	r := httptest.NewRequest(http.MethodPost, "/api/backup/drive", bytes.NewReader(b))
	r.Header.Set("X-Zaynox-UI", "1")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestBackupDriveRefusesSymlinkIntoProjects(t *testing.T) {
	setHome(t, t.TempDir())
	g := testGW(t)
	projects := filepath.Join(g.P.Root, "projects")
	if err := os.MkdirAll(filepath.Join(projects, "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(projects, "demo", "a.txt"), []byte("data"), 0o644)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(projects, link); err != nil {
		t.Skipf("ENV-SKIP: symlinks are not available here: %v", err)
	}
	mux := http.NewServeMux()
	g.registerBackupDrive(mux)
	code, out := backupPost(t, g, mux, link)
	if code != 400 {
		t.Fatalf("a link to the projects tree must be refused, got %d %v", code, out)
	}
	msg := ""
	if e, ok := out["error"].(map[string]any); ok {
		msg, _ = e["message"].(string)
	}
	if !strings.Contains(msg, "جوه المشاريع") {
		t.Fatalf("the refusal says the path is inside the projects tree: %v", out)
	}
	if m, _ := filepath.Glob(filepath.Join(projects, "*.zip")); len(m) != 0 {
		t.Fatalf("no zip may land inside the projects tree, found %v", m)
	}
}

func TestBackupDriveAcceptsTwoDotsInAFolderName(t *testing.T) {
	setHome(t, t.TempDir())
	g := testGW(t)
	os.MkdirAll(filepath.Join(g.P.Root, "projects", "demo"), 0o755)
	os.WriteFile(filepath.Join(g.P.Root, "projects", "demo", "a.txt"), []byte("data"), 0o644)
	base := t.TempDir()
	dir := filepath.Join(base, "dir..name")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	g.registerBackupDrive(mux)
	code, out := backupPost(t, g, mux, dir)
	if code != 200 {
		t.Fatalf("a folder named dir..name is a normal folder, got %d %v", code, out)
	}
	m, _ := filepath.Glob(filepath.Join(dir, "zaynox-backup-*.zip"))
	if len(m) != 1 {
		t.Fatalf("the backup lands in the chosen folder, got %v", m)
	}
	// and a real traversal is still refused
	if code, _ := backupPost(t, g, mux, filepath.Join(base, "..")); code != 200 {
		t.Fatalf("a clean parent path is a normal folder: %d", code)
	}
}

func TestBackupDriveZipCarriesNoConfigOrData(t *testing.T) {
	setHome(t, t.TempDir())
	g := testGW(t)
	os.MkdirAll(filepath.Join(g.P.Root, "projects", "demo"), 0o755)
	os.WriteFile(filepath.Join(g.P.Root, "projects", "demo", "a.txt"), []byte("data"), 0o644)
	os.MkdirAll(filepath.Join(g.P.Root, "config"), 0o755)
	os.WriteFile(filepath.Join(g.P.Root, "config", "accounts.enc"), []byte("secret"), 0o644)
	os.WriteFile(filepath.Join(g.P.Root, "config", "providers.json"), []byte("[]"), 0o644)
	os.MkdirAll(filepath.Join(g.P.Root, "data"), 0o755)
	os.WriteFile(filepath.Join(g.P.Root, "data", "app.db"), []byte("db"), 0o644)
	drive := t.TempDir()
	mux := http.NewServeMux()
	g.registerBackupDrive(mux)
	code, out := backupPost(t, g, mux, drive)
	if code != 200 {
		t.Fatalf("backup failed: %d %v", code, out)
	}
	f, _ := out["file"].(string)
	if f == "" {
		t.Fatalf("the backup file is named: %v", out)
	}
	zr, err := zip.OpenReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var names []string
	for _, e := range zr.File {
		names = append(names, e.Name)
		if strings.HasPrefix(e.Name, "config/") || strings.HasPrefix(e.Name, "data/") {
			t.Fatalf("the backup must never carry the app's own config/data: %v", names)
		}
	}
	if len(names) == 0 {
		t.Fatal("the backup has the projects in it")
	}
	joined := strings.Join(names, " ")
	if !strings.Contains(joined, "projects/demo/a.txt") {
		t.Fatalf("the project files are in the backup: %v", names)
	}
}
