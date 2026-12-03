package app

// End to end test of the GitHub import and export flow in githubsync.go.
// The real handlers (/api/github/import, /api/github/export), the real Gateway,
// the real HTTP client and the real zip/tree code run against a local HTTP server
// that behaves like the GitHub REST API (repos, git refs, commits, blobs, trees,
// zipball, 401/404/409/422 answers). Nothing in githubsync.go is replaced.

import (
	"archive/zip"
	"bytes"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
)

type e2eCommit struct {
	Tree, Parent, Message string
}

type e2eRepo struct {
	Private bool
	Default string
	Refs    map[string]string // branch -> commit sha
	Commits map[string]e2eCommit
	Trees   map[string]map[string]e2eEntry
}

type e2eEntry struct {
	Mode, SHA string
}

type e2eReq struct {
	Method, Path, Auth string
	Body               map[string]any
}

// e2eGitHub is a small stateful imitation of the GitHub API pieces the code uses.
type e2eGitHub struct {
	t             *testing.T
	mu            sync.Mutex
	token         string // the only token GitHub accepts
	repos         map[string]*e2eRepo
	blobs         map[string][]byte
	log           []e2eReq
	failRefUpdate bool // answer 422 to the branch fast-forward (someone pushed first)
}

func newE2EGitHub(t *testing.T, token string) *e2eGitHub {
	return &e2eGitHub{t: t, token: token, repos: map[string]*e2eRepo{}, blobs: map[string][]byte{}}
}

func e2eSHA(parts ...string) string {
	h := sha1.New()
	for _, p := range parts {
		io.WriteString(h, p)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// seed creates a repo with one commit on its default branch holding files.
func (f *e2eGitHub) seed(name string, private bool, files map[string]string) {
	r := &e2eRepo{Private: private, Default: "main", Refs: map[string]string{}, Commits: map[string]e2eCommit{}, Trees: map[string]map[string]e2eEntry{}}
	tree := map[string]e2eEntry{}
	for p, c := range files {
		sha := e2eSHA("blob", c)
		f.blobs[sha] = []byte(c)
		tree[p] = e2eEntry{"100644", sha}
	}
	ts := e2eSHA("tree", name, "seed")
	r.Trees[ts] = tree
	cs := e2eSHA("commit", name, "seed")
	r.Commits[cs] = e2eCommit{Tree: ts, Message: "seed"}
	r.Refs["main"] = cs
	f.repos[name] = r
}

// seedEmpty creates a repo with no commits at all (GitHub answers 409 on its refs).
func (f *e2eGitHub) seedEmpty(name string, private bool) {
	f.repos[name] = &e2eRepo{Private: private, Default: "main", Refs: map[string]string{}, Commits: map[string]e2eCommit{}, Trees: map[string]map[string]e2eEntry{}}
}

func (f *e2eGitHub) requests(method, prefix string) []e2eReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []e2eReq
	for _, r := range f.log {
		if r.Method == method && strings.HasPrefix(r.Path, prefix) {
			out = append(out, r)
		}
	}
	return out
}

func (f *e2eGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, _ := io.ReadAll(r.Body)
	var in map[string]any
	json.Unmarshal(raw, &in)
	f.log = append(f.log, e2eReq{r.Method, r.URL.EscapedPath(), r.Header.Get("Authorization"), in})
	out := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(v)
	}
	authed := r.Header.Get("Authorization") == "Bearer "+f.token
	if h := r.Header.Get("Authorization"); h != "" && !authed {
		out(401, map[string]any{"message": "Bad credentials"})
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/") // repos owner name rest...
	if len(parts) < 3 || parts[0] != "repos" {
		out(404, map[string]any{"message": "Not Found"})
		return
	}
	name := parts[1] + "/" + parts[2]
	repo := f.repos[name]
	// GitHub hides private repos from anyone without access and answers 404.
	if repo == nil || (repo.Private && !authed) {
		out(404, map[string]any{"message": "Not Found"})
		return
	}
	rest := strings.Join(parts[3:], "/")
	switch {
	case r.Method == "GET" && rest == "":
		out(200, map[string]any{"private": repo.Private, "default_branch": repo.Default, "permissions": map[string]any{"push": authed}})
	case r.Method == "GET" && (rest == "zipball" || strings.HasPrefix(rest, "zipball/")):
		ref := repo.Default
		if strings.HasPrefix(rest, "zipball/") {
			ref = strings.TrimPrefix(rest, "zipball/")
		}
		cs, ok := repo.Refs[ref]
		if !ok {
			if _, isCommit := repo.Commits[ref]; !isCommit {
				out(404, map[string]any{"message": "Not Found"})
				return
			}
			cs = ref
		}
		tree := repo.Trees[repo.Commits[cs].Tree]
		var paths []string
		for p := range tree {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		top := strings.ReplaceAll(name, "/", "-") + "-" + cs[:7] + "/"
		for _, p := range paths {
			wr, _ := zw.Create(top + p)
			wr.Write(f.blobs[tree[p].SHA])
		}
		zw.Close()
		w.Header().Set("Content-Type", "application/zip")
		w.Write(buf.Bytes())
	case r.Method == "GET" && strings.HasPrefix(rest, "git/ref/heads/"):
		cs, ok := repo.Refs[strings.TrimPrefix(rest, "git/ref/heads/")]
		if !ok {
			if len(repo.Refs) == 0 {
				out(409, map[string]any{"message": "Git Repository is empty."})
			} else {
				out(404, map[string]any{"message": "Not Found"})
			}
			return
		}
		out(200, map[string]any{"object": map[string]any{"sha": cs, "type": "commit"}})
	case r.Method == "GET" && strings.HasPrefix(rest, "git/commits/"):
		c, ok := repo.Commits[strings.TrimPrefix(rest, "git/commits/")]
		if !ok {
			out(404, map[string]any{"message": "Not Found"})
			return
		}
		out(200, map[string]any{"tree": map[string]any{"sha": c.Tree}})
	case r.Method == "POST" && rest == "git/blobs":
		if !authed {
			out(401, map[string]any{"message": "Requires authentication"})
			return
		}
		if in["encoding"] != "base64" {
			out(422, map[string]any{"message": "bad encoding"})
			return
		}
		data, err := base64.StdEncoding.DecodeString(in["content"].(string))
		if err != nil {
			out(422, map[string]any{"message": "bad content"})
			return
		}
		sha := e2eSHA("blob", string(data))
		f.blobs[sha] = data
		out(201, map[string]any{"sha": sha})
	case r.Method == "POST" && rest == "git/trees":
		tree := map[string]e2eEntry{}
		if bt, _ := in["base_tree"].(string); bt != "" {
			base, ok := repo.Trees[bt]
			if !ok {
				out(422, map[string]any{"message": "base_tree not found"})
				return
			}
			for k, v := range base {
				tree[k] = v
			}
		}
		for _, e := range in["tree"].([]any) {
			m := e.(map[string]any)
			sha, _ := m["sha"].(string)
			if _, ok := f.blobs[sha]; !ok {
				out(422, map[string]any{"message": "tree contains unknown blob"})
				return
			}
			tree[m["path"].(string)] = e2eEntry{m["mode"].(string), sha}
		}
		var keys []string
		for k, v := range tree {
			keys = append(keys, k+v.SHA)
		}
		sort.Strings(keys)
		ts := e2eSHA(append([]string{"tree"}, keys...)...)
		repo.Trees[ts] = tree
		out(201, map[string]any{"sha": ts})
	case r.Method == "POST" && rest == "git/commits":
		ts, _ := in["tree"].(string)
		if _, ok := repo.Trees[ts]; !ok {
			out(422, map[string]any{"message": "tree not found"})
			return
		}
		var parent string
		if ps, _ := in["parents"].([]any); len(ps) > 0 {
			parent, _ = ps[0].(string)
		}
		msg, _ := in["message"].(string)
		cs := e2eSHA("commit", ts, parent, msg)
		repo.Commits[cs] = e2eCommit{Tree: ts, Parent: parent, Message: msg}
		out(201, map[string]any{"sha": cs})
	case r.Method == "PATCH" && strings.HasPrefix(rest, "git/refs/heads/"):
		br := strings.TrimPrefix(rest, "git/refs/heads/")
		sha, _ := in["sha"].(string)
		old, ok := repo.Refs[br]
		if !ok {
			out(404, map[string]any{"message": "Reference does not exist"})
			return
		}
		if f.failRefUpdate || repo.Commits[sha].Parent != old {
			out(422, map[string]any{"message": "Update is not a fast forward"})
			return
		}
		repo.Refs[br] = sha
		out(200, map[string]any{})
	case r.Method == "POST" && rest == "git/refs":
		ref, _ := in["ref"].(string)
		sha, _ := in["sha"].(string)
		if !strings.HasPrefix(ref, "refs/heads/") {
			out(422, map[string]any{"message": "bad ref"})
			return
		}
		if _, ok := repo.Commits[sha]; !ok {
			out(422, map[string]any{"message": "sha not found"})
			return
		}
		repo.Refs[strings.TrimPrefix(ref, "refs/heads/")] = sha
		out(201, map[string]any{})
	default:
		out(404, map[string]any{"message": "Not Found"})
	}
}

// head returns the files at the tip of a branch as path -> content.
func (f *e2eGitHub) head(repo, branch string) map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.repos[repo]
	cs, ok := r.Refs[branch]
	if !ok {
		return nil
	}
	got := map[string]string{}
	for p, e := range r.Trees[r.Commits[cs].Tree] {
		got[p] = string(f.blobs[e.SHA])
	}
	return got
}

func e2eSetup(t *testing.T, token string) (*Gateway, *e2eGitHub) {
	g := s3GW(t)
	f := newE2EGitHub(t, token)
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	old := githubAPIBase
	githubAPIBase = srv.URL
	t.Cleanup(func() { githubAPIBase = old })
	return g, f
}

func e2eDisk(t *testing.T, root string) map[string]string {
	got := map[string]string{}
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() {
			b, _ := os.ReadFile(p)
			rel, _ := filepath.Rel(root, p)
			got[filepath.ToSlash(rel)] = string(b)
		}
		return nil
	})
	return got
}

func e2eEqual(t *testing.T, what string, got, want map[string]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: got %v want %v", what, got, want)
	}
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			t.Fatalf("%s: %s = %q (present=%v), want %q", what, k, g, ok, v)
		}
	}
}

func TestGitHubE2EImportPublicAndPrivate(t *testing.T) {
	const tok = "ghp_E2ETOKEN0123456789"
	g, f := e2eSetup(t, tok)
	files := map[string]string{"README.md": "# lib\n", "cmd/run/main.go": "package main\n", "docs/عربي.md": "مرحبا"}
	f.seed("acme/lib", false, files)
	f.seed("acme/secret", true, map[string]string{"a.txt": "private data"})

	// public repo, no token: works, and no Authorization header is sent at all
	w := s3Do(g, "POST", "/api/github/import", map[string]any{"repo": "https://github.com/acme/lib.git", "project": "libcopy"})
	if w.Code != 200 {
		t.Fatalf("import: %d %s", w.Code, w.Body.String())
	}
	var res map[string]any
	json.Unmarshal(w.Body.Bytes(), &res)
	if res["files"].(float64) != 3 || res["used_token"] != false || res["repo"] != "acme/lib" {
		t.Fatalf("result: %v", res)
	}
	e2eEqual(t, "imported files", e2eDisk(t, filepath.Join(g.P.Root, "projects", "libcopy")), files)
	zr := f.requests("GET", "/repos/acme/lib/zipball")
	if len(zr) != 1 || zr[0].Path != "/repos/acme/lib/zipball" || zr[0].Auth != "" {
		t.Fatalf("zipball requests: %+v", zr)
	}

	// a ref goes into the URL path
	w = s3Do(g, "POST", "/api/github/import", map[string]any{"repo": "acme/lib", "ref": "main", "project": "libref"})
	if w.Code != 200 {
		t.Fatalf("ref import: %d %s", w.Code, w.Body.String())
	}
	if zr := f.requests("GET", "/repos/acme/lib/zipball/main"); len(zr) != 1 {
		t.Fatalf("ref path not requested: %+v", f.log)
	}

	// private repo without a token: GitHub answers 404, the user is told to add a token
	w = s3Do(g, "POST", "/api/github/import", map[string]any{"repo": "acme/secret", "project": "sec"})
	if w.Code != 502 || !strings.Contains(w.Body.String(), "404") || !strings.Contains(w.Body.String(), "توكن") {
		t.Fatalf("private no token: %d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(g.P.Root, "projects", "sec")); err == nil {
		t.Fatal("project dir created after failed import")
	}

	// private repo with the right token: Bearer header is sent, content lands
	s3Token(t, g, tok)
	w = s3Do(g, "POST", "/api/github/import", map[string]any{"repo": "acme/secret", "project": "sec"})
	if w.Code != 200 || strings.Contains(w.Body.String(), tok) {
		t.Fatalf("private with token: %d %s", w.Code, w.Body.String())
	}
	e2eEqual(t, "private import", e2eDisk(t, filepath.Join(g.P.Root, "projects", "sec")), map[string]string{"a.txt": "private data"})
	zr = f.requests("GET", "/repos/acme/secret/zipball")
	if len(zr) != 2 || zr[1].Auth != "Bearer "+tok {
		t.Fatalf("auth header on private import: %+v", zr)
	}
}

func TestGitHubE2EImportFailures(t *testing.T) {
	const tok = "ghp_GOOD"
	g, f := e2eSetup(t, tok)
	f.seed("acme/secret", true, map[string]string{"a.txt": "x"})
	f.seed("acme/lib", false, map[string]string{"a.txt": "x"})
	f.seedEmpty("acme/blank", false)
	proj := func(n string) string { return filepath.Join(g.P.Root, "projects", n) }

	// bad token: GitHub 401 reaches the user as a token error, nothing is written
	s3Token(t, g, "ghp_WRONG")
	w := s3Do(g, "POST", "/api/github/import", map[string]any{"repo": "acme/secret", "project": "p1"})
	if w.Code != 502 || !strings.Contains(w.Body.String(), "401") {
		t.Fatalf("bad token: %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "ghp_WRONG") {
		t.Fatal("token echoed in error")
	}
	if _, err := os.Stat(proj("p1")); err == nil {
		t.Fatal("project created after 401")
	}

	// missing repo: 404 with a message that names the repo problem
	s3Token(t, g, tok)
	w = s3Do(g, "POST", "/api/github/import", map[string]any{"repo": "acme/nope", "project": "p2"})
	if w.Code != 502 || !strings.Contains(w.Body.String(), "404") {
		t.Fatalf("missing repo: %d %s", w.Code, w.Body.String())
	}
	// missing ref on an existing repo
	w = s3Do(g, "POST", "/api/github/import", map[string]any{"repo": "acme/lib", "ref": "no-such-branch", "project": "p3"})
	if w.Code != 502 || !strings.Contains(w.Body.String(), "404") {
		t.Fatalf("missing ref: %d %s", w.Code, w.Body.String())
	}
	// a repo whose archive has no files
	w = s3Do(g, "POST", "/api/github/import", map[string]any{"repo": "acme/blank", "project": "p4"})
	if w.Code == 200 {
		t.Fatalf("blank repo import succeeded: %s", w.Body.String())
	}
	for _, n := range []string{"p2", "p3", "p4"} {
		if _, err := os.Stat(proj(n)); err == nil {
			t.Fatalf("project %s created by failed import", n)
		}
	}

	// bad input is rejected before any request is made
	before := len(f.log)
	for _, body := range []map[string]any{
		{"repo": "no-slash"},
		{"repo": "a/b", "ref": "bad ref!"},
		{"repo": "a/b", "project": "../escape"},
	} {
		if w := s3Do(g, "POST", "/api/github/import", body); w.Code != 400 {
			t.Fatalf("%v: want 400 got %d", body, w.Code)
		}
	}
	if len(f.log) != before {
		t.Fatalf("invalid input reached GitHub: %+v", f.log[before:])
	}

	// existing project is protected, and a failed overwrite keeps the old files
	os.MkdirAll(proj("keep"), 0o755)
	os.WriteFile(filepath.Join(proj("keep"), "mine.txt"), []byte("mine"), 0o644)
	if w := s3Do(g, "POST", "/api/github/import", map[string]any{"repo": "acme/lib", "project": "keep"}); w.Code != 409 {
		t.Fatalf("want 409 got %d", w.Code)
	}
	if w := s3Do(g, "POST", "/api/github/import", map[string]any{"repo": "acme/nope", "project": "keep", "overwrite": true}); w.Code != 502 {
		t.Fatalf("overwrite from missing repo: %d", w.Code)
	}
	e2eEqual(t, "kept project", e2eDisk(t, proj("keep")), map[string]string{"mine.txt": "mine"})
}

func TestGitHubE2EImportDropsUnsafeEntries(t *testing.T) {
	g, f := e2eSetup(t, "t")
	f.seed("acme/lib", false, map[string]string{"ok.txt": "ok", ".env": "S=1", "node_modules/x/i.js": "x", "../evil.txt": "bad", "a/../../evil2.txt": "bad"})
	w := s3Do(g, "POST", "/api/github/import", map[string]any{"repo": "acme/lib", "project": "safe"})
	if w.Code != 200 {
		t.Fatalf("import: %d %s", w.Code, w.Body.String())
	}
	e2eEqual(t, "safe import", e2eDisk(t, filepath.Join(g.P.Root, "projects", "safe")), map[string]string{"ok.txt": "ok"})
	for _, p := range []string{"evil.txt", "evil2.txt"} {
		for _, base := range []string{g.P.Root, filepath.Join(g.P.Root, "projects")} {
			if _, err := os.Stat(filepath.Join(base, p)); err == nil {
				t.Fatalf("zip slip wrote %s under %s", p, base)
			}
		}
	}
}

func TestGitHubE2EExport(t *testing.T) {
	const tok = "ghp_E2EEXPORT"
	g, f := e2eSetup(t, tok)
	s3Token(t, g, tok)
	f.seed("acme/priv", true, map[string]string{"README.md": "old readme", "keep.txt": "stays"})

	d := filepath.Join(g.P.Root, "projects", "demo")
	s3Project(t, g, "demo") // main.go, src/a.txt, plus .env and node_modules that must not leave
	os.WriteFile(filepath.Join(d, "README.md"), []byte("new readme"), 0o644)
	os.WriteFile(filepath.Join(d, "run.sh"), []byte("#!/bin/sh\n"), 0o755)

	w := s3Do(g, "POST", "/api/github/export", map[string]any{"repo": "acme/priv", "project": "demo", "message": "e2e push"})
	if w.Code != 200 {
		t.Fatalf("export: %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), tok) {
		t.Fatal("token in response")
	}
	var res map[string]any
	json.Unmarshal(w.Body.Bytes(), &res)
	if res["branch"] != "main" || res["files"].(float64) != 4 || res["private"] != true {
		t.Fatalf("result: %v", res)
	}
	commit := res["commit"].(string)
	if res["url"] != "https://github.com/acme/priv/commit/"+commit {
		t.Fatalf("url: %v", res["url"])
	}

	// what GitHub now holds: the project files merged over the old tree, no secrets
	e2eEqual(t, "repo head", f.head("acme/priv", "main"), map[string]string{
		"README.md": "new readme", "keep.txt": "stays", "main.go": "package main\n", "src/a.txt": "hello", "run.sh": "#!/bin/sh\n",
	})
	f.mu.Lock()
	r := f.repos["acme/priv"]
	c := r.Commits[r.Refs["main"]]
	if r.Refs["main"] != commit || c.Message != "e2e push" || c.Parent != e2eSHA("commit", "acme/priv", "seed") {
		t.Fatalf("commit chain: ref=%s commit=%s %+v", r.Refs["main"], commit, c)
	}
	wantMode := "100755"
	if runtime.GOOS == "windows" {
		wantMode = "100644" // NTFS has no exec bit to read, so the app has none to record
	}
	if m := r.Trees[c.Tree]["run.sh"].Mode; m != wantMode {
		t.Fatalf("exec bit lost: %s", m)
	}
	if m := r.Trees[c.Tree]["main.go"].Mode; m != "100644" {
		t.Fatalf("mode of main.go: %s", m)
	}
	for _, b := range f.blobs {
		if strings.Contains(string(b), "SECRET=1") {
			t.Fatal(".env content reached GitHub")
		}
	}
	f.mu.Unlock()

	// the requests the real code made, in order, each with the token
	var seq []string
	f.mu.Lock()
	for _, rq := range f.log {
		if rq.Auth != "Bearer "+tok {
			t.Fatalf("request without token: %+v", rq)
		}
		seq = append(seq, rq.Method+" "+rq.Path)
	}
	f.mu.Unlock()
	if seq[0] != "GET /repos/acme/priv" || seq[1] != "GET /repos/acme/priv/git/ref/heads/main" || seq[len(seq)-1] != "PATCH /repos/acme/priv/git/refs/heads/main" {
		t.Fatalf("request order: %v", seq)
	}
	if n := len(f.requests("POST", "/repos/acme/priv/git/blobs")); n != 4 {
		t.Fatalf("blob uploads: %d", n)
	}
	if n := len(f.requests("POST", "/repos/acme/priv/git/commits")); n != 1 {
		t.Fatalf("commits created: %d", n)
	}
	// the decision log records the export without the token
	if b, _ := os.ReadFile(filepath.Join(g.P.Root, "decisions.log")); strings.Contains(string(b), tok) {
		t.Fatal("token logged")
	}

	// round trip: import what was exported into a new project, compare with disk
	w = s3Do(g, "POST", "/api/github/import", map[string]any{"repo": "acme/priv", "project": "back"})
	if w.Code != 200 {
		t.Fatalf("roundtrip import: %d %s", w.Code, w.Body.String())
	}
	back := e2eDisk(t, filepath.Join(g.P.Root, "projects", "back"))
	want := e2eDisk(t, d)
	delete(want, ".env")
	delete(want, "node_modules/x/i.js")
	want["keep.txt"] = "stays"
	e2eEqual(t, "roundtrip", back, want)
}

func TestGitHubE2EExportNewBranchAndDefaults(t *testing.T) {
	const tok = "ghp_B"
	g, f := e2eSetup(t, tok)
	s3Token(t, g, tok)
	f.seed("acme/priv", true, map[string]string{"base.txt": "base"})
	s3Project(t, g, "demo")

	// missing branch on a non-empty repo: created from the default branch, ref created by POST
	w := s3Do(g, "POST", "/api/github/export", map[string]any{"repo": "acme/priv", "project": "demo", "branch": "feature/x"})
	if w.Code != 200 {
		t.Fatalf("new branch: %d %s", w.Code, w.Body.String())
	}
	if got := f.head("acme/priv", "feature/x"); got["base.txt"] != "base" || got["main.go"] != "package main\n" {
		t.Fatalf("feature branch content: %v", got)
	}
	if got := f.head("acme/priv", "main"); len(got) != 1 {
		t.Fatalf("main was touched: %v", got)
	}
	if len(f.requests("POST", "/repos/acme/priv/git/refs")) != 1 || len(f.requests("PATCH", "/")) != 0 {
		t.Fatalf("expected ref create, not update: %+v", f.log)
	}
	// default message mentions the project
	f.mu.Lock()
	r := f.repos["acme/priv"]
	msg := r.Commits[r.Refs["feature/x"]].Message
	f.mu.Unlock()
	if !strings.HasPrefix(msg, "Zaynox export: demo") {
		t.Fatalf("default message: %q", msg)
	}
}

func TestGitHubE2EExportFailures(t *testing.T) {
	const tok = "ghp_GOODEXPORT"
	g, f := e2eSetup(t, tok)
	f.seed("acme/priv", true, map[string]string{"base.txt": "base"})
	f.seed("acme/pub", false, map[string]string{"base.txt": "base"})
	f.seedEmpty("acme/fresh", true)
	s3Project(t, g, "demo")
	pushes := func() int { return len(f.requests("POST", "/")) + len(f.requests("PATCH", "/")) }
	exp := func(repo string, extra map[string]any) *httptest.ResponseRecorder {
		b := map[string]any{"repo": repo, "project": "demo"}
		for k, v := range extra {
			b[k] = v
		}
		return s3Do(g, "POST", "/api/github/export", b)
	}

	// no token saved: refused locally, GitHub is never contacted
	if w := exp("acme/priv", nil); w.Code != 400 || len(f.log) != 0 {
		t.Fatalf("no token: %d %s reqs=%d", w.Code, w.Body.String(), len(f.log))
	}

	// bad token: the first GitHub call answers 401, nothing is pushed
	s3Token(t, g, "ghp_BAD")
	w := exp("acme/priv", nil)
	if w.Code != 502 || !strings.Contains(w.Body.String(), "401") || strings.Contains(w.Body.String(), "ghp_BAD") {
		t.Fatalf("bad token: %d %s", w.Code, w.Body.String())
	}
	if pushes() != 0 {
		t.Fatalf("push attempted with a bad token: %+v", f.log)
	}

	s3Token(t, g, tok)
	// missing repo
	w = exp("acme/missing", nil)
	if w.Code != 502 || !strings.Contains(w.Body.String(), "404") || pushes() != 0 {
		t.Fatalf("missing repo: %d %s", w.Code, w.Body.String())
	}
	// public repo is refused unless allow_public, and nothing is uploaded
	w = exp("acme/pub", nil)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "public") || pushes() != 0 {
		t.Fatalf("public refused: %d %s", w.Code, w.Body.String())
	}
	if w = exp("acme/pub", map[string]any{"allow_public": true}); w.Code != 200 {
		t.Fatalf("allow_public: %d %s", w.Code, w.Body.String())
	}

	// repo with no commits: clear message, no blobs uploaded, repo still has no refs
	before := pushes()
	w = exp("acme/fresh", nil)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "فاضي") {
		t.Fatalf("empty repo: %d %s", w.Code, w.Body.String())
	}
	if pushes() != before || f.head("acme/fresh", "main") != nil {
		t.Fatal("empty repo was modified")
	}
	if len(f.requests("GET", "/repos/acme/fresh/git/ref/heads/main")) != 1 {
		t.Fatalf("ref was not probed: %+v", f.log)
	}

	// project with no files (only skipped ones), and a project that does not exist
	empty := filepath.Join(g.P.Root, "projects", "hollow")
	os.MkdirAll(filepath.Join(empty, "node_modules"), 0o755)
	os.WriteFile(filepath.Join(empty, ".env"), []byte("S=1"), 0o644)
	before = len(f.log)
	w = s3Do(g, "POST", "/api/github/export", map[string]any{"repo": "acme/priv", "project": "hollow"})
	if w.Code != 400 {
		t.Fatalf("hollow project: %d %s", w.Code, w.Body.String())
	}
	w = s3Do(g, "POST", "/api/github/export", map[string]any{"repo": "acme/priv", "project": "ghost"})
	if w.Code != 404 {
		t.Fatalf("missing project: %d %s", w.Code, w.Body.String())
	}
	if len(f.log) != before {
		t.Fatalf("GitHub contacted for unexportable project: %+v", f.log[before:])
	}

	// invalid branch name never reaches the git endpoints
	if w = exp("acme/priv", map[string]any{"branch": "bad branch"}); w.Code != 400 {
		t.Fatalf("bad branch: %d %s", w.Code, w.Body.String())
	}

	// someone else moved the branch while we were pushing: 422 is reported, branch unchanged
	f.failRefUpdate = true
	tip := f.repos["acme/priv"].Refs["main"]
	w = exp("acme/priv", nil)
	if w.Code != 502 || !strings.Contains(w.Body.String(), "422") {
		t.Fatalf("ref update conflict: %d %s", w.Code, w.Body.String())
	}
	if f.repos["acme/priv"].Refs["main"] != tip {
		t.Fatal("branch moved despite failed update")
	}
}

func TestGitHubE2EUnreachableServer(t *testing.T) {
	g := s3GW(t)
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // nothing listens any more
	old := githubAPIBase
	githubAPIBase = url
	defer func() { githubAPIBase = old }()
	w := s3Do(g, "POST", "/api/github/import", map[string]any{"repo": "a/b", "project": "x"})
	if w.Code != 502 {
		t.Fatalf("unreachable: %d %s", w.Code, w.Body.String())
	}
	s3Token(t, g, "ghp_NETERR_TOKEN")
	s3Project(t, g, "demo")
	w = s3Do(g, "POST", "/api/github/export", map[string]any{"repo": "a/b", "project": "demo"})
	if w.Code != 502 || strings.Contains(w.Body.String(), "ghp_NETERR_TOKEN") {
		t.Fatalf("unreachable export: %d %s", w.Code, w.Body.String())
	}
}
