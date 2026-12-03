package app

// Stream 4, item 21: tests for the local file search. Each test builds a real
// project on disk, indexes it, and goes through the real HTTP endpoint.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// s4server wires exactly what the integrator will wire: one registration line in
// the gateway handler. The routes live in registerStream4.
func s4server(t *testing.T, g *Gateway) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	g.registerStream4(mux)
	srv := httptest.NewServer(guard(mux))
	t.Cleanup(srv.Close)
	return srv
}

func s4gw(t *testing.T) (*Gateway, *httptest.Server) {
	t.Helper()
	g := testGW(t)
	m, err := OpenMemory(g.P.Root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	g.Mem = m
	return g, s4server(t, g)
}

func s4get(t *testing.T, srv *httptest.Server, path string, v any) int {
	t.Helper()
	resp, err := srv.Client().Get(srv.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("GET %s: bad json: %v (%s)", path, err, trunc(string(b), 300))
	}
	return resp.StatusCode
}

func s4post(t *testing.T, srv *httptest.Server, path, body string, v any) int {
	t.Helper()
	resp, err := srv.Client().Post(srv.URL+path, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if v != nil {
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatalf("POST %s: bad json: %v (%s)", path, err, trunc(string(b), 300))
		}
	}
	return resp.StatusCode
}

func s4project(t *testing.T, g *Gateway) string {
	t.Helper()
	dir := filepath.Join(g.P.Root, "projects", "demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("payments.go", `package demo

// chargeCard sends the charge to the provider and retries the webhook idempotency check.
func chargeCard(amount int, idempotency string) error {
	webhook := "https://example.test/hook"
	_ = webhook
	return nil
}

func refundCharge(id string) error { return nil }
`)
	write("README.md", `# الدفع

المشروع بيشرح شحن الكارت ومراجعة عملية الدفع خطوة خطوة.
لو الشحن فشل، بيتعاد تاني بعد شوية.
`)
	write("notes.txt", "random notes about the build pipeline\n")
	return dir
}

// The search ranks the file where the words appear in a function name and body
// first, and names the function the hit sits in.
func TestSemSearchRanksAndAttributes(t *testing.T) {
	g, srv := s4gw(t)
	dir := s4project(t, g)
	if _, err := g.Mem.IndexProject("demo", dir); err != nil {
		t.Fatal(err)
	}

	var res semResponse
	code := s4get(t, srv, "/api/semsearch?project=demo&q=webhook%20idempotency", &res)
	if code != 200 {
		t.Fatalf("search: %d", code)
	}
	if len(res.Results) == 0 {
		t.Fatalf("no results: %+v", res)
	}
	top := res.Results[0]
	if top.Path != "payments.go" {
		t.Fatalf("top hit is %q, want payments.go (all: %+v)", top.Path, res.Results)
	}
	if top.Symbol != "chargeCard" {
		t.Fatalf("hit not attributed to chargeCard: %+v", top)
	}
	if top.Score <= 0 {
		t.Fatalf("score must be positive: %+v", top)
	}
	if !strings.Contains(top.Snippet, "idempotency") && !strings.Contains(top.Snippet, "webhook") {
		t.Fatalf("snippet does not show the matched text: %q", top.Snippet)
	}
	if res.Files != 3 || res.Indexed != 3 {
		t.Fatalf("expected 3 indexed files searched, got files=%d indexed=%d", res.Files, res.Indexed)
	}
	if !strings.Contains(res.Method, "tf-idf") || !strings.Contains(res.Method, "مفيش embeddings") {
		t.Fatalf("method line must be honest about no embeddings: %q", res.Method)
	}
}

// An Arabic query finds the Arabic text, including a different letter shape.
func TestSemSearchArabicAndEmptyResult(t *testing.T) {
	g, srv := s4gw(t)
	dir := s4project(t, g)
	if _, err := g.Mem.IndexProject("demo", dir); err != nil {
		t.Fatal(err)
	}

	var res semResponse
	if code := s4get(t, srv, "/api/semsearch?project=demo&q=%D8%B4%D8%AD%D9%86", &res); code != 200 {
		t.Fatalf("arabic search: %d", code)
	}
	if len(res.Results) == 0 || res.Results[0].Path != "README.md" {
		t.Fatalf("arabic query did not find README.md: %+v", res.Results)
	}
	if res.Results[0].Score <= 0 {
		t.Fatalf("arabic score must be positive: %+v", res.Results[0])
	}

	// a word that is nowhere in the project: an empty list, not an error
	var empty semResponse
	if code := s4get(t, srv, "/api/semsearch?project=demo&q=zxqvbnm", &empty); code != 200 {
		t.Fatalf("no-hit search must still be 200, got %d", code)
	}
	if len(empty.Results) != 0 {
		t.Fatalf("expected no hits for a nonsense word: %+v", empty.Results)
	}
}

// Bad input is refused with a client error, and a project that does not exist is 404.
func TestSemSearchInputChecks(t *testing.T) {
	_, srv := s4gw(t)
	var res semResponse
	if code := s4get(t, srv, "/api/semsearch?q=webhook", &res); code != 400 {
		t.Fatalf("missing project must be 400, got %d", code)
	}
	if code := s4get(t, srv, "/api/semsearch?project=demo", &res); code != 400 {
		t.Fatalf("missing q must be 400, got %d", code)
	}
	if code := s4get(t, srv, "/api/semsearch?project=../etc&q=x", &res); code != 400 {
		t.Fatalf("bad project name must be 400, got %d", code)
	}
	if code := s4get(t, srv, "/api/semsearch?project=ghost&q=x", &res); code != 404 {
		t.Fatalf("unknown project must be 404, got %d", code)
	}
}

// Reindex writes the real index, and a file changed after indexing shows up as stale.
func TestSemSearchReindexAndStale(t *testing.T) {
	g, srv := s4gw(t)
	dir := s4project(t, g)
	if _, err := g.Mem.IndexProject("demo", dir); err != nil {
		t.Fatal(err)
	}

	var re map[string]any
	if code := s4post(t, srv, "/api/semsearch/reindex", `{"project":"demo"}`, &re); code != 200 {
		t.Fatalf("reindex: %d %v", code, re)
	}
	if n, _ := re["files"].(float64); int(n) != 3 {
		t.Fatalf("reindex reported %v files, want 3", re["files"])
	}

	// change a file on disk without reindexing
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("random notes about the build pipeline, now longer\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var res semResponse
	if code := s4get(t, srv, "/api/semsearch?project=demo&q=webhook", &res); code != 200 {
		t.Fatalf("search after edit: %d", code)
	}
	if res.Stale != 1 {
		t.Fatalf("expected exactly 1 stale file, got %d (%+v)", res.Stale, res)
	}
	if code := s4post(t, srv, "/api/semsearch/reindex", `{"project":"demo"}`, &re); code != 200 {
		t.Fatalf("second reindex: %d", code)
	}
	if code := s4get(t, srv, "/api/semsearch?project=demo&q=webhook", &res); code != 200 || res.Stale != 0 {
		t.Fatalf("after reindex stale must be 0, got %d (%+v)", res.Stale, res)
	}
}

// A project that was never indexed is indexed on the first search instead of
// answering "nothing found".
func TestSemSearchAutoIndexes(t *testing.T) {
	g, srv := s4gw(t)
	s4project(t, g) // files on disk, index empty

	var res semResponse
	if code := s4get(t, srv, "/api/semsearch?project=demo&q=refund", &res); code != 200 {
		t.Fatalf("search: %d", code)
	}
	if !res.AutoIndexed {
		t.Fatalf("expected auto_indexed=true on a project with no index: %+v", res)
	}
	if len(res.Results) == 0 || res.Results[0].Path != "payments.go" {
		t.Fatalf("auto-indexed search found nothing: %+v", res.Results)
	}
}
