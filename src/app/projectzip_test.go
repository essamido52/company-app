package app

// Project import from a zip the owner picked: real extraction rules, no path
// escapes, no secret files, no silent overwrite.

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for name, content := range files {
		f, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(content))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// importPost posts a base64 zip to the real endpoint through this stream's mux.
func importPost(t *testing.T, g *Gateway, body map[string]any) (int, map[string]any) {
	t.Helper()
	mux := http.NewServeMux()
	g.registerProjectZip(mux)
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/api/projects/import-zip", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

// A zip made by compressing a folder imports under that folder's name stripped,
// so the project root is the project itself and not one folder deeper.
func TestImportZipStripsTheSingleTopFolder(t *testing.T) {
	g := testGW(t)
	data := zipOf(t, map[string]string{
		"myapp/index.html":     "<h1>hi</h1>",
		"myapp/src/app.js":     "console.log(1)\n",
		"myapp/node_modules/x": "junk",
	})
	code, out := importPost(t, g, map[string]any{"project": "imp1", "content_base64": b64(data)})
	if code != 200 || out["error"] != nil {
		t.Fatalf("import failed: %d %v", code, out)
	}
	dir := filepath.Join(g.P.Root, "projects", "imp1")
	if b, err := os.ReadFile(filepath.Join(dir, "index.html")); err != nil || string(b) != "<h1>hi</h1>" {
		t.Fatalf("index.html must land at the project root: %v %q", err, b)
	}
	if _, err := os.Stat(filepath.Join(dir, "src", "app.js")); err != nil {
		t.Fatalf("nested file missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "node_modules")); !os.IsNotExist(err) {
		t.Fatal("node_modules must never be imported")
	}
}

// A flat zip (files at the root, no common folder) keeps its paths exactly.
func TestImportZipKeepsPathsWhenThereIsNoTopFolder(t *testing.T) {
	g := testGW(t)
	data := zipOf(t, map[string]string{"README.md": "hi", "main.py": "print(1)\n"})
	code, out := importPost(t, g, map[string]any{"project": "imp2", "content_base64": b64(data)})
	if code != 200 || out["error"] != nil {
		t.Fatalf("import failed: %d %v", code, out)
	}
	dir := filepath.Join(g.P.Root, "projects", "imp2")
	for _, f := range []string{"README.md", "main.py"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Fatalf("%s missing: %v", f, err)
		}
	}
}

// Secrets and path escapes never reach the disk, and they are reported as skipped.
func TestImportZipRefusesSecretsAndEscapes(t *testing.T) {
	g := testGW(t)
	data := zipOf(t, map[string]string{
		"app/app.py":      "print(1)\n",
		"app/.env":        "API_KEY=secret\n",
		"app/keys/id.pem": "-----BEGIN-----\n",
		"../evil.sh":      "rm -rf /\n",
	})
	code, out := importPost(t, g, map[string]any{"project": "imp3", "content_base64": b64(data)})
	if code != 200 || out["error"] != nil {
		t.Fatalf("import failed: %d %v", code, out)
	}
	dir := filepath.Join(g.P.Root, "projects", "imp3")
	// this zip has no single top folder (it also carries ../evil.sh), so paths stay as they are
	if _, err := os.Stat(filepath.Join(dir, "app", "app.py")); err != nil {
		t.Fatalf("the real file must be there: %v", err)
	}
	for _, bad := range []string{"app/.env", "app/keys/id.pem"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(bad))); !os.IsNotExist(err) {
			t.Fatalf("%s must never be written (err=%v)", bad, err)
		}
	}
	if _, err := os.Stat(filepath.Join(g.P.Root, "evil.sh")); !os.IsNotExist(err) {
		t.Fatal("a path escape must never be written outside the project")
	}
	if n, _ := out["skipped"].(float64); n < 2 {
		t.Fatalf("skipped must be reported, got %v", out["skipped"])
	}
}

// An existing project is never overwritten silently.
func TestImportZipDoesNotOverwriteWithoutPermission(t *testing.T) {
	g := testGW(t)
	scProject(t, g, "imp4", map[string]string{"keep.txt": "old"})
	data := zipOf(t, map[string]string{"keep.txt": "new"})
	code, out := importPost(t, g, map[string]any{"project": "imp4", "content_base64": b64(data)})
	if code != 409 || out["error"] == nil {
		t.Fatalf("a non-empty project must be refused: %d %v", code, out)
	}
	dir := filepath.Join(g.P.Root, "projects", "imp4")
	if b, _ := os.ReadFile(filepath.Join(dir, "keep.txt")); string(b) != "old" {
		t.Fatalf("the file must be untouched: %q", b)
	}
	code, out = importPost(t, g, map[string]any{"project": "imp4", "content_base64": b64(data), "overwrite": true})
	if code != 200 || out["error"] != nil {
		t.Fatalf("overwrite must work when asked: %d %v", code, out)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "keep.txt")); string(b) != "new" {
		t.Fatalf("overwrite did not write: %q", b)
	}
}

// Junk in: a clear Arabic refusal, not a half imported project.
func TestImportZipRefusesJunk(t *testing.T) {
	g := testGW(t)
	code, out := importPost(t, g, map[string]any{"project": "imp5", "content_base64": b64([]byte("not a zip"))})
	if code != 400 || !strings.Contains(toString(out["error"]), "zip") {
		t.Fatalf("junk must be refused with a clear reason: %d %v", code, out)
	}
	code, out = importPost(t, g, map[string]any{"project": "imp6", "content_base64": b64(zipOf(t, map[string]string{"a/.env": "x"}))})
	if code != 400 {
		t.Fatalf("a zip of nothing but secrets must be refused: %d %v", code, out)
	}
}

func toString(v any) string {
	if m, ok := v.(map[string]any); ok {
		if s, ok := m["message"].(string); ok {
			return s
		}
	}
	s, _ := v.(string)
	return s
}
