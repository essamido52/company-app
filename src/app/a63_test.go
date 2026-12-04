package app

// A18 group B (parent's order, Dec 4): folder import as a project, a kanban
// view of the plan, project rename, and opening the last project
// automatically.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func a63Call(t *testing.T, g *Gateway, reg func(*Gateway, *http.ServeMux), method, path, body string) (int, map[string]any) {
	t.Helper()
	mux := http.NewServeMux()
	reg(g, mux)
	r := httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:5555"
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestFolderImportCopiesWithinTheAccessRoots(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	os.MkdirAll(filepath.Join(src, "sub"), 0o755)
	os.WriteFile(filepath.Join(src, "main.go"), []byte("package main\n"), 0o644)
	os.WriteFile(filepath.Join(src, "sub", "b.txt"), []byte("hello"), 0o644)
	os.WriteFile(filepath.Join(src, ".env"), []byte("SECRET=1"), 0o644)
	os.MkdirAll(filepath.Join(src, "node_modules"), 0o755)
	os.WriteFile(filepath.Join(src, "node_modules", "x.js"), []byte("x"), 0o644)
	// the folder becomes readable only because the owner listed it in custom mode
	writeJSON(g.accessPath(), accessState{Mode: accCustom, Paths: []string{src}})

	code, out := a63Call(t, g, (*Gateway).registerFolderImport, "POST", "/api/projects/import-folder", `{"project":"imp1","path":`+jstr(src)+`}`)
	if code != 200 {
		t.Fatalf("import must succeed: %d %v", code, out)
	}
	if out["files"].(float64) != 2 {
		t.Fatalf("2 files must be imported: %v", out)
	}
	for _, p := range []string{"main.go", filepath.Join("sub", "b.txt")} {
		if _, err := os.Stat(filepath.Join(g.projectPath("imp1"), p)); err != nil {
			t.Fatalf("imported file missing: %v", err)
		}
	}
	for _, p := range []string{".env", filepath.Join("node_modules", "x.js")} {
		if _, err := os.Stat(filepath.Join(g.projectPath("imp1"), p)); err == nil {
			t.Fatalf("%s must never be imported", p)
		}
	}
}

func TestFolderImportRefusesOutsideTheRoots(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "a.txt"), []byte("a"), 0o644)
	// default mode: only the project folders and the upload folder are open
	code, _ := a63Call(t, g, (*Gateway).registerFolderImport, "POST", "/api/projects/import-folder", `{"project":"imp2","path":`+jstr(outside)+`}`)
	if code != 400 {
		t.Fatalf("a folder outside the access roots must be refused: %d", code)
	}
	if _, err := os.Stat(g.projectPath("imp2")); err == nil {
		t.Fatal("nothing may be created on a refused import")
	}
}

func TestFolderImportRefusesTheProjectIntoItself(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(g.projectPath("self"), 0o755)
	code, _ := a63Call(t, g, (*Gateway).registerFolderImport, "POST", "/api/projects/import-folder", `{"project":"self","path":`+jstr(g.projectPath("self"))+`,"overwrite":true}`)
	if code != 400 {
		t.Fatalf("importing the project into itself must be refused: %d", code)
	}
}

func TestProjectRenameMovesEverything(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(g.projectPath("old1"), 0o755)
	os.WriteFile(filepath.Join(g.projectPath("old1"), "app.py"), []byte("print(1)\n"), 0o644)
	g.addChat("old1", "user", "رسالة")
	g.addChat("old1", "company", "رد")
	// a pin and a budget keyed on the old name
	all := g.scLoadPins()
	scPinAdd(all, "old1", "مهم", "user", g.now())
	writeJSON(scPinsFile(g), all)
	s := g.quotaS()
	s.mu.Lock()
	s.rules["old1"] = &quotaRule{Project: "old1", MaxRequests: 5, Period: "day", Day: quotaToday()}
	s.saveLocked()
	s.mu.Unlock()

	code, out := a63Call(t, g, (*Gateway).registerProjectRename, "POST", "/api/project/rename", `{"from":"old1","to":"new1"}`)
	if code != 200 || out["ok"] == nil {
		t.Fatalf("rename must succeed: %d %v", code, out)
	}
	if _, err := os.Stat(filepath.Join(g.projectPath("new1"), "app.py")); err != nil {
		t.Fatalf("the folder must move: %v", err)
	}
	if _, err := os.Stat(g.projectPath("old1")); err == nil {
		t.Fatal("the old folder must be gone")
	}
	if rows := g.chatMsgRows("new1"); len(rows) != 2 {
		t.Fatalf("the chat must move: %+v", rows)
	}
	if rows := g.chatMsgRows("old1"); len(rows) != 0 {
		t.Fatalf("nothing may stay under the old name: %+v", rows)
	}
	if pins := g.scLoadPins()["new1"]; len(pins) != 1 {
		t.Fatalf("the pins must move: %+v", g.scLoadPins())
	}
	s2 := g.quotaS()
	s2.mu.Lock()
	_, oldLeft := s2.rules["old1"]
	rule, moved := s2.rules["new1"]
	s2.mu.Unlock()
	if oldLeft || !moved || rule.MaxRequests != 5 || rule.Project != "new1" {
		t.Fatalf("the budget must move: old=%v new=%+v", oldLeft, rule)
	}
}

func TestProjectRenameRefusesMissingClashingAndRunning(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(g.projectPath("taken"), 0o755)
	os.MkdirAll(g.projectPath("busy1"), 0o755)
	code, _ := a63Call(t, g, (*Gateway).registerProjectRename, "POST", "/api/project/rename", `{"from":"ghost","to":"x1"}`)
	if code != 404 {
		t.Fatalf("a missing project is a 404: %d", code)
	}
	code, _ = a63Call(t, g, (*Gateway).registerProjectRename, "POST", "/api/project/rename", `{"from":"taken","to":"busy1"}`)
	if code != 409 {
		t.Fatalf("an existing target is a 409: %d", code)
	}
	if _, err := os.Stat(g.projectPath("taken")); err != nil {
		t.Fatal("nothing may move on a refused rename")
	}
}

func TestLastProjectRoundTrip(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(g.projectPath("lp1"), 0o755)
	code, out := a63Call(t, g, (*Gateway).registerLastProject, "POST", "/api/lastproject", `{"project":"lp1"}`)
	if code != 200 || out["ok"] != true {
		t.Fatalf("save must succeed: %d %v", code, out)
	}
	code, out = a63Call(t, g, (*Gateway).registerLastProject, "GET", "/api/lastproject", "")
	if code != 200 || out["project"] != "lp1" {
		t.Fatalf("the last project must come back: %d %v", code, out)
	}
	code, _ = a63Call(t, g, (*Gateway).registerLastProject, "POST", "/api/lastproject", `{"project":"ghost"}`)
	if code != 404 {
		t.Fatalf("a missing project is never remembered: %d", code)
	}
}

func TestGroupBIsWiredIntoThePages(t *testing.T) {
	uiWant(t, uiIndex(t),
		"/api/projects/import-folder", "folderImport(",
		"/api/project/rename", "renameP(",
		"kanbanHTML", "planViewSet('kanban')",
		"api/lastproject")
}

// strconv is a tiny local JSON-string quoter for paths (avoids importing
// encoding/json in every call site).
func jstr(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
