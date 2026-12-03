package app

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func s3GW(t *testing.T) *Gateway {
	g := testGW(t)
	m, err := OpenMemory(g.P.Root)
	if err != nil {
		t.Fatal(err)
	}
	g.Mem = m
	t.Cleanup(func() { m.Close() })
	return g
}

func s3Token(t *testing.T, g *Gateway, tok string) {
	k, err := loadMasterKey(g.P)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := encrypt(k, []byte(tok))
	if err != nil {
		t.Fatal(err)
	}
	g.settings.GhSyncTokenEnc = string(enc)
}

func s3Project(t *testing.T, g *Gateway, name string) {
	d := filepath.Join(g.P.Root, "projects", name)
	os.MkdirAll(filepath.Join(d, "src"), 0o755)
	os.MkdirAll(filepath.Join(d, "node_modules", "x"), 0o755)
	os.WriteFile(filepath.Join(d, "main.go"), []byte("package main\n"), 0o644)
	os.WriteFile(filepath.Join(d, "src", "a.txt"), []byte("hello"), 0o644)
	os.WriteFile(filepath.Join(d, ".env"), []byte("SECRET=1"), 0o644)
	os.WriteFile(filepath.Join(d, "node_modules", "x", "i.js"), []byte("x"), 0o644)
}

func s3Do(g *Gateway, method, path string, body any) *httptest.ResponseRecorder {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	mux := http.NewServeMux()
	g.registerStream3(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(method, "http://127.0.0.1"+path, rd))
	return w
}

func TestStream3ExportPackage(t *testing.T) {
	g := s3GW(t)
	s3Project(t, g, "demo")
	g.Mem.ImportPlan("demo", "# مرحلة\n1. اعمل كذا\n2. اعمل كذا تاني\n")
	g.Mem.DB.Exec(`INSERT INTO chat_msgs(project,ts,who,text) VALUES('demo','t','user','key sk-abcdefgh12345678 here')`)
	w := s3Do(g, "GET", "/api/project/export-package?project=demo", nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("code %d %s", w.Code, w.Body.String())
	}
	zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	have := map[string][]byte{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		have[f.Name] = b
	}
	for _, n := range []string{"files/main.go", "files/src/a.txt", "plan.json", "plan.md", "chat.json", "events.json", "checkpoints.json", "manifest.json"} {
		if _, ok := have[n]; !ok {
			t.Fatalf("missing %s in package", n)
		}
	}
	if _, ok := have["files/.env"]; ok {
		t.Fatal("secret file packed")
	}
	if _, ok := have["files/node_modules/x/i.js"]; ok {
		t.Fatal("node_modules packed")
	}
	if strings.Contains(string(have["chat.json"]), "sk-abcdefgh") {
		t.Fatal("key leaked in chat")
	}
	var man pkgManifest
	if err := json.Unmarshal(have["manifest.json"], &man); err != nil {
		t.Fatal(err)
	}
	if man.Plan.Total != 2 || man.Counts["files"] != 2 || len(man.Skipped) != 2 {
		t.Fatalf("manifest wrong: %+v", man)
	}
	for _, f := range man.Files {
		if f.Path == "main.go" && f.SHA256 != sha(have["files/main.go"]) {
			t.Fatal("sha mismatch")
		}
	}
	if s3Do(g, "GET", "/api/project/export-package?project=nope", nil).Code != 404 {
		t.Fatal("want 404")
	}
	if s3Do(g, "GET", "/api/project/export-package?project=../x", nil).Code != 400 {
		t.Fatal("want 400")
	}
	if s3Do(g, "GET", "/api/project/export-manifest?project=demo", nil).Code != 200 {
		t.Fatal("manifest endpoint")
	}
}

type fakeGH struct {
	t        *testing.T
	private  bool
	empty    bool
	blobs    map[string]string
	treePush []map[string]any
	patched  string
	auths    map[string]bool
}

func (f *fakeGH) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.auths[r.Header.Get("Authorization")] = true
	body, _ := io.ReadAll(r.Body)
	var in map[string]any
	json.Unmarshal(body, &in)
	out := func(code int, v any) {
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(v)
	}
	p := r.URL.Path
	switch {
	case r.Method == "GET" && strings.HasSuffix(p, "/zipball") || strings.Contains(p, "/zipball/"):
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for n, c := range map[string]string{"o-r-abc/README.md": "# hi", "o-r-abc/pkg/x.go": "package x", "o-r-abc/.env": "S=1", "o-r-abc/../../evil.txt": "bad"} {
			wr, _ := zw.Create(n)
			wr.Write([]byte(c))
		}
		zw.Close()
		w.Write(buf.Bytes())
	case r.Method == "GET" && p == "/repos/o/r":
		out(200, map[string]any{"private": f.private, "default_branch": "main"})
	case r.Method == "GET" && p == "/repos/o/r/git/ref/heads/main":
		if f.empty {
			out(409, map[string]any{})
			return
		}
		out(200, map[string]any{"object": map[string]any{"sha": "c0"}})
	case r.Method == "GET" && p == "/repos/o/r/git/commits/c0":
		out(200, map[string]any{"tree": map[string]any{"sha": "t0"}})
	case r.Method == "POST" && p == "/repos/o/r/git/blobs":
		raw, _ := base64.StdEncoding.DecodeString(in["content"].(string))
		sha := "b" + string(rune('0'+len(f.blobs)))
		f.blobs[sha] = string(raw)
		out(201, map[string]any{"sha": sha})
	case r.Method == "POST" && p == "/repos/o/r/git/trees":
		if in["base_tree"] != "t0" {
			f.t.Errorf("base_tree %v", in["base_tree"])
		}
		for _, e := range in["tree"].([]any) {
			f.treePush = append(f.treePush, e.(map[string]any))
		}
		out(201, map[string]any{"sha": "t1"})
	case r.Method == "POST" && p == "/repos/o/r/git/commits":
		if in["parents"].([]any)[0] != "c0" || in["tree"] != "t1" {
			f.t.Errorf("bad commit %v", in)
		}
		out(201, map[string]any{"sha": "c1"})
	case r.Method == "PATCH" && p == "/repos/o/r/git/refs/heads/main":
		f.patched = in["sha"].(string)
		out(200, map[string]any{})
	default:
		out(404, map[string]any{})
	}
}

func TestStream3GitHubExport(t *testing.T) {
	g := s3GW(t)
	s3Project(t, g, "demo")
	f := &fakeGH{t: t, private: true, blobs: map[string]string{}, auths: map[string]bool{}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	old := githubAPIBase
	githubAPIBase = srv.URL
	defer func() { githubAPIBase = old }()

	// no token: refused, nothing sent
	w := s3Do(g, "POST", "/api/github/export", map[string]any{"repo": "o/r", "project": "demo"})
	if w.Code != 400 || len(f.auths) != 0 {
		t.Fatalf("no-token: %d %s", w.Code, w.Body.String())
	}
	s3Token(t, g, "ghp_TESTTOKEN123456")
	if st := s3Do(g, "GET", "/api/github/status", nil); !strings.Contains(st.Body.String(), `"has_token":true`) || strings.Contains(st.Body.String(), "ghp_") {
		t.Fatal("status wrong " + st.Body.String())
	}
	w = s3Do(g, "POST", "/api/github/export", map[string]any{"repo": "o/r", "project": "demo"})
	if w.Code != 200 {
		t.Fatalf("export %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "ghp_") {
		t.Fatal("token in response")
	}
	if f.patched != "c1" || len(f.treePush) != 2 {
		t.Fatalf("patched=%q tree=%v", f.patched, f.treePush)
	}
	for _, c := range f.blobs {
		if strings.Contains(c, "SECRET") {
			t.Fatal(".env pushed")
		}
	}
	if !f.auths["Bearer ghp_TESTTOKEN123456"] {
		t.Fatal("token not used")
	}
	// public repo refused unless allowed
	f.private = false
	w = s3Do(g, "POST", "/api/github/export", map[string]any{"repo": "o/r", "project": "demo"})
	if w.Code != 400 || !strings.Contains(w.Body.String(), "public") {
		t.Fatalf("public: %d %s", w.Code, w.Body.String())
	}
	// empty repo gives a clear message
	f.private, f.empty = true, true
	w = s3Do(g, "POST", "/api/github/export", map[string]any{"repo": "o/r", "project": "demo"})
	if w.Code != 400 || !strings.Contains(w.Body.String(), "فاضي") {
		t.Fatalf("empty: %d %s", w.Code, w.Body.String())
	}
	if s3Do(g, "POST", "/api/github/export", map[string]any{"repo": "bad repo", "project": "demo"}).Code != 400 {
		t.Fatal("bad repo accepted")
	}
	if s3Do(g, "GET", "/api/github/export", nil).Code != 405 {
		t.Fatal("GET should be 405")
	}
}

func TestStream3GitHubImport(t *testing.T) {
	g := s3GW(t)
	f := &fakeGH{t: t, blobs: map[string]string{}, auths: map[string]bool{}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	old := githubAPIBase
	githubAPIBase = srv.URL
	defer func() { githubAPIBase = old }()

	w := s3Do(g, "POST", "/api/github/import", map[string]any{"repo": "https://github.com/o/r.git", "project": "imp"})
	if w.Code != 200 {
		t.Fatalf("import %d %s", w.Code, w.Body.String())
	}
	d := filepath.Join(g.P.Root, "projects", "imp")
	b, err := os.ReadFile(filepath.Join(d, "pkg", "x.go"))
	if err != nil || string(b) != "package x" {
		t.Fatalf("file missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(d, ".env")); err == nil {
		t.Fatal("secret file imported")
	}
	if _, err := os.Stat(filepath.Join(g.P.Root, "projects", "evil.txt")); err == nil {
		t.Fatal("zip slip")
	}
	if f.auths["Bearer "] {
		t.Fatal("empty bearer sent")
	}
	// existing non-empty project is protected
	w = s3Do(g, "POST", "/api/github/import", map[string]any{"repo": "o/r", "project": "imp"})
	if w.Code != 409 {
		t.Fatalf("want 409 got %d", w.Code)
	}
	os.WriteFile(filepath.Join(d, "local.txt"), []byte("l"), 0o644)
	w = s3Do(g, "POST", "/api/github/import", map[string]any{"repo": "o/r", "project": "imp", "overwrite": true})
	if w.Code != 200 {
		t.Fatalf("overwrite %d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(d, "local.txt")); err == nil {
		t.Fatal("overwrite kept old file")
	}
	// roundtrip: imported project exports as a package
	if s3Do(g, "GET", "/api/project/export-package?project=imp", nil).Code != 200 {
		t.Fatal("roundtrip export failed")
	}
	if s3Do(g, "POST", "/api/github/import", map[string]any{"repo": "nonsense"}).Code != 400 {
		t.Fatal("bad repo accepted")
	}
}

// The diagnostics token is approved for diagnostics upload only: GitHub project
// sync must not borrow it. Without its own token, export refuses.
func TestGitHubSyncTokenIsSeparateFromDiagnostics(t *testing.T) {
	g := s3GW(t)
	k, err := loadMasterKey(g.P)
	if err != nil {
		t.Fatal(err)
	}
	enc, _ := encrypt(k, []byte("diag-token-value"))
	g.settings.DiagTokenEnc = string(enc)
	if tok := g.ghSyncToken(); tok != "" {
		t.Fatalf("github sync used the diagnostics token: %q", tok)
	}
	if w := s3Do(g, "GET", "/api/github/status", nil); !strings.Contains(w.Body.String(), `"has_token":false`) {
		t.Fatalf("status claims a token: %s", w.Body.String())
	}
	s3Project(t, g, "demo")
	if w := s3Do(g, "POST", "/api/github/export", map[string]any{"repo": "o/r", "project": "demo"}); w.Code != 400 || !strings.Contains(w.Body.String(), "توكن") {
		t.Fatalf("export without its own token: %d %s", w.Code, w.Body.String())
	}
	// its own token works
	s3Token(t, g, "own-token")
	if tok := g.ghSyncToken(); tok != "own-token" {
		t.Fatalf("own token not readable: %q", tok)
	}
	if tok := g.diagToken(); tok != "diag-token-value" {
		t.Fatalf("diagnostics token disturbed: %q", tok)
	}
}
