package app

// Group (ب) items that turned out already built: these tests prove them.
// 142: the cross-project file search really walks every project and the
// endpoint returns project+file+line+text per hit.

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileSearchSpansEveryProject(t *testing.T) {
	setHome(t, t.TempDir())
	g := testGW(t)
	for name, content := range map[string]string{
		"alpha": "func login() { /* token here */ }\n",
		"beta":  "def login():\n    return 'token here'\n",
	} {
		dir := filepath.Join(g.P.Root, "projects", name)
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "main.txt"), []byte(content), 0o644)
	}
	hits := g.searchAllFiles("token here", 100)
	projects := map[string]bool{}
	for _, h := range hits {
		projects[h.Project] = true
		if h.File == "" || h.Line == 0 || h.Text == "" {
			t.Fatalf("every hit must carry file, line and text: %+v", h)
		}
	}
	if !projects["alpha"] || !projects["beta"] {
		t.Fatalf("the search must span every project, got %v", projects)
	}
	// the endpoint serves the same shape
	mux := http.NewServeMux()
	g.registerFileSearch(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/search/files?q=token+here", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "\"alpha\"") || !strings.Contains(w.Body.String(), "\"beta\"") {
		t.Fatalf("endpoint: %d %s", w.Code, w.Body)
	}
	// an empty query searches nothing
	if got := g.searchAllFiles("  ", 100); got != nil {
		t.Fatalf("an empty query must not walk the tree, got %v", got)
	}
}
