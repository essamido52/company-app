package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRepoPackRespectsIgnoreAndSecrets(t *testing.T) {
	g := testGW(t)
	dir := filepath.Join(g.P.Root, "projects", "demo")
	os.MkdirAll(filepath.Join(dir, "src"), 0o755)
	os.WriteFile(filepath.Join(dir, "src", "main.go"), []byte("package main\nfunc main(){}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("# demo\n"), 0o644)
	os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("ignored.txt\nnode_modules\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "ignored.txt"), []byte("secret text\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "leak.go"), []byte("package demo\nvar k = \"sk-proj-Q7fK2mZx9RtLp4Vw8BnC3sYh6JdG1aE5u\"\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "img.png"), []byte{0x89, 'P', 'N', 'G', 0, 0, 0}, 0o644)

	res := repoPack(dir, "demo")
	if res.Files != 3 {
		t.Fatalf("expected 2 files, got %d (%v)", res.Files, res.Included)
	}
	if !strings.Contains(res.Text, "package main") || !strings.Contains(res.Text, "# demo") {
		t.Fatalf("pack missing content")
	}
	if strings.Contains(res.Text, "sk-proj-Q7fK2mZx9RtLp4Vw8BnC3sYh6JdG1aE5u") {
		t.Fatalf("a secret leaked into the pack")
	}
	if res.Secrets == 0 {
		t.Fatalf("secret file should have been counted")
	}
	if strings.Contains(res.Text, "secret text") {
		t.Fatalf("ignored file leaked into the pack")
	}
}

func TestRepoPackEndpoint(t *testing.T) {
	g := testGW(t)
	dir := filepath.Join(g.P.Root, "projects", "demo")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("package demo\n"), 0o644)
	mux := http.NewServeMux()
	g.registerRepoPack(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, localReq("GET", "http://127.0.0.1:8787/api/repopack?project=demo", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "package demo") {
		t.Fatalf("endpoint: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, localReq("GET", "http://127.0.0.1:8787/api/repopack?project=nope", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "hint") {
		t.Fatalf("missing project should be a neutral hint: %d %s", rec.Code, rec.Body.String())
	}
}
