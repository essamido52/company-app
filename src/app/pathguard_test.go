package app

// The path guards, one test per place that used to answer for itself:
//   - a file link into ~/.ssh was read by the file search and its content came
//     back in the hits (and from there into the model context);
//   - a folder link was refused, so the file link was the hole;
//   - the drive backup wrote inside the projects tree and inside data/;
//   - ~/.ssh could be added as an allowed root while the card said keys folders
//     are closed in every mode.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func guardCall(t *testing.T, g *Gateway, reg func(*Gateway, *http.ServeMux), method, path, body string) (int, map[string]any) {
	t.Helper()
	mux := http.NewServeMux()
	reg(g, mux)
	r := httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:5555"
	r.Header.Set("X-Zaynox-UI", "1")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestSearchFilesNeverReadsAKeyFileThroughALink(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	g := testGW(t)
	proj := filepath.Join(g.P.Root, "projects", "demo")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(proj, "notes.txt"), []byte("hello PRIVATEKEY world\n"), 0o644)
	keyDir := filepath.Join(home, ".ssh")
	os.MkdirAll(keyDir, 0o755)
	keyFile := filepath.Join(keyDir, "id_rsa")
	os.WriteFile(keyFile, []byte("PRIVATEKEY-real-secret\n"), 0o600)
	if err := os.Symlink(keyFile, filepath.Join(proj, "k.txt")); err != nil {
		t.Skipf("ENV-SKIP: symlinks are not available here: %v", err)
	}
	if err := os.Symlink(keyDir, filepath.Join(proj, "keys")); err != nil {
		t.Skipf("ENV-SKIP: symlinks are not available here: %v", err)
	}
	code, out := guardCall(t, g, (*Gateway).registerFileSearch, "GET", "/api/search/files?q=PRIVATEKEY", "")
	if code != 200 {
		t.Fatalf("search answers: %d %v", code, out)
	}
	hits, _ := out["hits"].([]any)
	for _, h := range hits {
		m, _ := h.(map[string]any)
		if f, _ := m["file"].(string); f == "k.txt" || strings.HasPrefix(f, "keys") {
			t.Fatalf("a key file came back through a link: %v", m)
		}
		if txt, _ := m["text"].(string); strings.Contains(txt, "real-secret") {
			t.Fatalf("the key content was read: %v", m)
		}
	}
	// the project's own file is still searched
	found := false
	for _, h := range hits {
		m, _ := h.(map[string]any)
		if f, _ := m["file"].(string); f == "notes.txt" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the project's own file must still be searched: %v", hits)
	}
}

func TestFolderImportRefusesAKeyFolderLink(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	g := testGW(t)
	keyDir := filepath.Join(home, ".ssh")
	os.MkdirAll(keyDir, 0o755)
	os.WriteFile(filepath.Join(keyDir, "id_rsa"), []byte("k"), 0o600)
	link := filepath.Join(t.TempDir(), "link-to-keys")
	if err := os.Symlink(keyDir, link); err != nil {
		t.Skipf("ENV-SKIP: symlinks are not available here: %v", err)
	}
	// the custom mode makes the link's folder an allowed root, so the only thing
	// left standing between the import and the keys is the keys rule itself
	guardCall(t, g, (*Gateway).registerAccess, "POST", "/api/access/paths",
		`{"action":"add","path":`+jstr(filepath.Dir(link))+`}`)
	guardCall(t, g, (*Gateway).registerAccess, "POST", "/api/access/mode", `{"mode":"custom"}`)
	code, out := guardCall(t, g, (*Gateway).registerFolderImport, "POST", "/api/projects/import-folder",
		`{"project":"imp1","path":`+jstr(link)+`}`)
	if code != 400 {
		t.Fatalf("importing a key folder through a link must be refused, got %d %v", code, out)
	}
}

func TestBackupDriveRefusesTheAppsOwnDataFolder(t *testing.T) {
	setHome(t, t.TempDir())
	g := testGW(t)
	os.MkdirAll(filepath.Join(g.P.Root, "projects", "demo"), 0o755)
	os.MkdirAll(g.P.Data(), 0o755)
	os.WriteFile(filepath.Join(g.P.Data(), "app.db"), []byte("db"), 0o644)
	mux := http.NewServeMux()
	g.registerBackupDrive(mux)
	for _, dir := range []string{g.P.Data(), g.P.Config(), g.P.Root} {
		b, _ := json.Marshal(map[string]string{"path": dir})
		r := httptest.NewRequest(http.MethodPost, "/api/backup/drive", bytes.NewReader(b))
		r.Header.Set("X-Zaynox-UI", "1")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatalf("a backup inside the app's own folder must be refused: %s -> %d %s", dir, w.Code, w.Body)
		}
	}
	if m, _ := filepath.Glob(filepath.Join(g.P.Data(), "zaynox-backup-*.zip")); len(m) != 0 {
		t.Fatalf("no zip may land in the data folder: %v", m)
	}
}

func TestAccessRefusesAKeysFolderAsARoot(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	g := testGW(t)
	keyDir := filepath.Join(home, ".ssh")
	os.MkdirAll(keyDir, 0o755)
	code, out := guardCall(t, g, (*Gateway).registerAccess, "POST", "/api/access/paths",
		`{"action":"add","path":`+jstr(keyDir)+`}`)
	if code != 400 {
		t.Fatalf("~/.ssh as an allowed root must be refused, got %d %v", code, out)
	}
	msg := ""
	if e, ok := out["error"].(map[string]any); ok {
		msg, _ = e["message"].(string)
	}
	if !strings.Contains(msg, "مجلد مفاتيح") {
		t.Fatalf("the refusal says it is a keys folder: %v", out)
	}
	// a normal folder is still accepted
	ok := t.TempDir()
	if code, out := guardCall(t, g, (*Gateway).registerAccess, "POST", "/api/access/paths",
		`{"action":"add","path":`+jstr(ok)+`}`); code != 200 {
		t.Fatalf("a normal folder is still allowed: %d %v", code, out)
	}
}
