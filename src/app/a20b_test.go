package app

// A20b: three access modes. Each allows what is inside its roots and refuses what is outside,
// the switch is explicit and logged, and it changes the real API, not just the screen.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func accSetup(t *testing.T) (*Gateway, *http.ServeMux, string, string, string) {
	t.Helper()
	setHome(t, t.TempDir())
	g := testGW(t)
	proj := filepath.Join(g.P.Root, "projects", "demo")
	os.MkdirAll(proj, 0o755)
	inProj := filepath.Join(proj, "a.txt")
	os.WriteFile(inProj, []byte("project"), 0o644)
	outside := t.TempDir()
	outFile := filepath.Join(outside, "b.txt")
	os.WriteFile(outFile, []byte("outside"), 0o644)
	mux := http.NewServeMux()
	g.registerAccess(mux)
	g.registerDocText(mux)
	return g, mux, inProj, outFile, outside
}

func accPost(mux *http.ServeMux, path string, v any, remote string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(v)
	r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
	r.RemoteAddr = remote
	r.Header.Set("X-Zaynox-UI", "1")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

// docOK asks the real /api/doctext endpoint whether it will read the file.
func docOK(mux *http.ServeMux, path string) bool {
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/doctext?path="+url.QueryEscape(path), nil))
	var out struct {
		OK bool `json:"ok"`
	}
	json.Unmarshal(w.Body.Bytes(), &out)
	return out.OK
}

func TestAccessDefaultIsProjectFoldersOnly(t *testing.T) {
	g, mux, inProj, outFile, _ := accSetup(t)
	if g.accessLoad().Mode != accProjects {
		t.Fatal("the default must be project folders only")
	}
	if !docOK(mux, inProj) || docOK(mux, outFile) {
		t.Fatal("default: the project file is readable, the outside file is not")
	}
}

func TestAccessWholeMachineNeedsTheWarningAndOpensOutside(t *testing.T) {
	g, mux, inProj, outFile, _ := accSetup(t)
	w := accPost(mux, "/api/access/mode", map[string]any{"mode": "machine"}, "127.0.0.1:5000")
	if w.Code != 409 || !strings.Contains(w.Body.String(), "الجهاز كله") || g.accessLoad().Mode != accProjects {
		t.Fatalf("whole machine must show the warning and change nothing without a confirmation: %d %s", w.Code, w.Body.String())
	}
	w = accPost(mux, "/api/access/mode", map[string]any{"mode": "machine", "confirm_whole_machine": true}, "127.0.0.1:5000")
	if w.Code != 200 || g.accessLoad().Mode != accMachine {
		t.Fatalf("a confirmed switch must apply: %d %s", w.Code, w.Body.String())
	}
	if !docOK(mux, outFile) || !docOK(mux, inProj) {
		t.Fatal("whole machine: files outside the project folders are readable on the real API")
	}
	// the closed places stay closed in this mode
	if docOK(mux, filepath.Join(g.P.Data(), "access.json")) {
		t.Fatal("the app's data folder (keys) must stay closed in every mode")
	}
	home, _ := os.UserHomeDir()
	os.MkdirAll(filepath.Join(home, ".ssh"), 0o755)
	os.WriteFile(filepath.Join(home, ".ssh", "id_rsa"), []byte("k"), 0o600)
	if docOK(mux, filepath.Join(home, ".ssh", "id_rsa")) {
		t.Fatal("a keys folder must stay closed in every mode")
	}
	// and back
	accPost(mux, "/api/access/mode", map[string]any{"mode": "projects"}, "127.0.0.1:5000")
	if docOK(mux, outFile) {
		t.Fatal("switching back must close the outside file again, on the API")
	}
}

func TestAccessCustomAllowsOnlyTheListedFolders(t *testing.T) {
	g, mux, inProj, outFile, outside := accSetup(t)
	other := t.TempDir()
	otherFile := filepath.Join(other, "c.txt")
	os.WriteFile(otherFile, []byte("other"), 0o644)

	accPost(mux, "/api/access/mode", map[string]any{"mode": "custom"}, "127.0.0.1:5000")
	if docOK(mux, outFile) || docOK(mux, inProj) {
		t.Fatal("custom with an empty list allows nothing")
	}
	if w := accPost(mux, "/api/access/paths", map[string]any{"action": "add", "path": outside}, "127.0.0.1:5000"); w.Code != 200 {
		t.Fatalf("add: %d %s", w.Code, w.Body.String())
	}
	if !docOK(mux, outFile) || docOK(mux, otherFile) {
		t.Fatal("custom: the listed folder is readable and an unlisted one is not")
	}
	// the screen's view says exactly what is allowed
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/access", nil))
	var v struct {
		Mode  string   `json:"mode"`
		Roots []string `json:"roots"`
		Log   []struct{ Who, From, To string }
	}
	json.Unmarshal(w.Body.Bytes(), &v)
	if v.Mode != accCustom || len(v.Roots) != 1 || len(v.Log) < 2 {
		t.Fatalf("the view must say the mode, the exact roots and the log: %s", w.Body.String())
	}
	// refused entries
	for name, p := range map[string]string{"relative": "some/dir", "missing": filepath.Join(other, "nope"), "a file": otherFile, "app data": g.P.Data(), "filesystem root": string(filepath.Separator)} {
		if w := accPost(mux, "/api/access/paths", map[string]any{"action": "add", "path": p}, "127.0.0.1:5000"); w.Code == 200 {
			t.Errorf("%s must not be added", name)
		}
	}
	accPost(mux, "/api/access/paths", map[string]any{"action": "remove", "path": outside}, "127.0.0.1:5000")
	if docOK(mux, outFile) {
		t.Fatal("removing the folder from the list closes it on the API")
	}
}

func TestAccessSwitchIsLoggedAndOnlyFromThisMachine(t *testing.T) {
	g, mux, _, _, _ := accSetup(t)
	if w := accPost(mux, "/api/access/mode", map[string]any{"mode": "machine", "confirm_whole_machine": true}, "203.0.113.9:4000"); w.Code != 403 || g.accessLoad().Mode != accProjects {
		t.Fatalf("a request from another machine must not switch the mode: %d", w.Code)
	}
	if w := accPost(mux, "/api/access/mode", map[string]any{"mode": "everything"}, "127.0.0.1:5000"); w.Code != 400 {
		t.Fatalf("an unknown mode is refused: %d", w.Code)
	}
	accPost(mux, "/api/access/mode", map[string]any{"mode": "custom"}, "127.0.0.1:5000")
	st := g.accessLoad()
	if len(st.Log) != 1 || st.Log[0].From != accProjects || st.Log[0].To != accCustom || st.Log[0].At == "" || !strings.Contains(st.Log[0].Who, "شاشة") {
		t.Fatalf("the log must say who, when, from what and to what: %+v", st.Log)
	}
	// an unreadable or unknown stored value falls back to the closed mode
	os.WriteFile(g.accessPath(), []byte(`{"mode":"whatever"}`), 0o644)
	if g.accessLoad().Mode != accProjects {
		t.Fatal("an unknown stored mode must mean project folders only")
	}
}

// removing a folder must close it however the path is spelled, and a re-added one opens again.
func TestAccessRemoveClosesTheFolderWhateverTheSpelling(t *testing.T) {
	_, mux, _, _, _ := accSetup(t)
	real := t.TempDir()
	if r, err := filepath.EvalSymlinks(real); err == nil {
		real = r
	}
	file := filepath.Join(real, "f.txt")
	os.WriteFile(file, []byte("x"), 0o644)
	alias := filepath.Join(t.TempDir(), "alias")
	symlinked := os.Symlink(real, alias) == nil // Windows without the privilege cannot: the other spellings still run
	spellings := map[string]string{
		"as stored":     real,
		"trailing sep":  real + string(filepath.Separator),
		"dot segment":   filepath.Join(real, "sub", ".."),
		"via a symlink": alias,
	}
	if !symlinked {
		delete(spellings, "via a symlink")
	}
	os.MkdirAll(filepath.Join(real, "sub"), 0o755)
	accPost(mux, "/api/access/mode", map[string]any{"mode": "custom"}, "127.0.0.1:5000")
	for name, sp := range spellings {
		if w := accPost(mux, "/api/access/paths", map[string]any{"action": "add", "path": real}, "127.0.0.1:5000"); w.Code != 200 {
			t.Fatalf("%s: add %d", name, w.Code)
		}
		if !docOK(mux, file) {
			t.Fatalf("%s: listed folder must be readable", name)
		}
		if w := accPost(mux, "/api/access/paths", map[string]any{"action": "remove", "path": sp}, "127.0.0.1:5000"); w.Code != 200 {
			t.Fatalf("%s: remove %d %s", name, w.Code, w.Body.String())
		}
		if docOK(mux, file) {
			t.Fatalf("%s: removing the folder must close it right away", name)
		}
		// removed and added back: open again, and removing again closes it again
		accPost(mux, "/api/access/paths", map[string]any{"action": "add", "path": sp}, "127.0.0.1:5000")
		if !docOK(mux, file) {
			t.Fatalf("%s: a re-added folder must open again", name)
		}
		accPost(mux, "/api/access/paths", map[string]any{"action": "remove", "path": real}, "127.0.0.1:5000")
		if docOK(mux, file) {
			t.Fatalf("%s: removed again must close again", name)
		}
	}
	if w := accPost(mux, "/api/access/paths", map[string]any{"action": "remove", "path": real}, "127.0.0.1:5000"); w.Code != 404 {
		t.Fatalf("removing an unlisted folder is a 404, got %d", w.Code)
	}
}
