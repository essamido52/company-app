package app

// Shared helpers for the Stream C tests. Every test in this stream is named
// TestStreamC... so one -run pattern covers the whole stream.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// scCall serves one request through this stream's own mux, the same mux the
// merger wires into the app with registerStreamC.
func scCall(t *testing.T, g *Gateway, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		rd = bytes.NewReader(b)
	}
	mux := http.NewServeMux()
	g.registerStreamC(mux)
	r := httptest.NewRequest(method, "http://127.0.0.1"+path, rd)
	r.RemoteAddr = "127.0.0.1:5555"
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func scPost(t *testing.T, g *Gateway, path string, body any) (int, map[string]any) {
	t.Helper()
	return scCall(t, g, "POST", path, body)
}

func scGet(t *testing.T, g *Gateway, path string) (int, map[string]any) {
	t.Helper()
	return scCall(t, g, "GET", path, nil)
}

// scProject makes a project folder with the given files and returns its path.
func scProject(t *testing.T, g *Gateway, name string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(g.P.Root, "projects", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for p, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func scRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

// scFakeDoer stands in for the network: it counts calls and answers with canned text.
type scFakeDoer struct {
	calls  int
	status int
	body   string
	err    error
}

func (f *scFakeDoer) Do(r *http.Request) (*http.Response, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	status := f.status
	if status == 0 {
		status = 200
	}
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(bytes.NewBufferString(f.body)),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
	}, nil
}

// TestStreamCGetSafe walks every Stream C route with a bare GET. The app's own
// self-check sweeps routes this way, so none of them may answer 5xx.
func TestStreamCGetSafe(t *testing.T) {
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerStreamC(mux)
	routes := []string{
		"/api/patch/format", "/api/diff/list", "/api/git/milestone", "/api/git/log",
		"/api/websearch", "/api/websearch/settings", "/api/run/logs", "/api/vision/compare",
		"/api/usage/history", "/api/notify", "/api/tray", "/api/quick-ask", "/api/templates",
		"/api/plugin-tools", "/api/schedule", "/api/clipboard/analyze", "/api/uploads",
		"/api/md/render", "/api/codeblocks", "/api/request/state", "/api/pins", "/api/notes",
		"/api/uiprefs", "/api/autostart", "/api/accounts/bulk", "/api/health/heatmap",
		"/api/context/meter", "/api/readme/gen", "/api/changelog", "/api/chat/export-md",
		"/api/runs/compare", "/api/filepicker",
	}
	for _, p := range routes {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1"+p, nil))
		if w.Code >= 500 {
			t.Fatalf("%s answered %d: %s", p, w.Code, w.Body.String())
		}
	}
}
