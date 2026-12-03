package app

import (
	"os"
	"path/filepath"
	"testing"
)

// The endpoint count is only worth trusting when it comes from the real source.
// These tests pin both halves: the scan counts every registration form, and with
// no source next to the binary the scorecard keeps the honest minimum label.

func TestScanEndpointsCountsEveryRegistrationForm(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(filepath.Join(src, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile := func(name, body string) {
		if err := os.WriteFile(filepath.Join(src, "app", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("a.go", "package app\n\nfunc wire(g *Gateway, mux *http.ServeMux) {\n\tg.regAPI(mux, \"/api/one\", h)\n\tg.regAPI(mux, \"/api/two\", h)\n\tmux.HandleFunc(\"/api/three\", h)\n\tmux.Handle(\"/api/four\", h)\n}\n")
	writeFile("b.go", "package app\n\nfunc wire2(g *Gateway, mux *http.ServeMux) {\n\tg.regAPI(mux, \"/api/one\", h) // a duplicate must not be counted twice\n\tg.regAPI(mux, \"/v1/chat/completions\", h)\n}\n")
	writeFile("skip_test.go", "package app\n\nfunc t2(g *Gateway, mux *http.ServeMux) {\n\tg.regAPI(mux, \"/api/testonly\", h)\n}\n")

	paths, files, ok := scanRoutesIn(src)
	if !ok {
		t.Fatal("scan found nothing")
	}
	if files != 2 {
		t.Fatalf("files = %d, want 2 (test files are skipped)", files)
	}
	want := map[string]bool{"/api/one": true, "/api/two": true, "/api/three": true, "/api/four": true, "/v1/chat/completions": true}
	if len(paths) != len(want) {
		t.Fatalf("paths = %v, want %d unique", paths, len(want))
	}
	for _, p := range paths {
		if !want[p] {
			t.Fatalf("unexpected path %q", p)
		}
	}
	for _, p := range paths {
		if p == "/api/testonly" {
			t.Fatal("a test file's route was counted")
		}
	}
}

func TestEndpointCountFallsBackToMinimum(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "zaynox")
	if err := os.WriteFile(exe, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	n, label, note, scan := endpointCount(exe, 213)
	if scan.Found {
		t.Fatalf("scan claims to have found source next to a lone binary: %+v", scan)
	}
	if n != 213 || label != scoreUnknown {
		t.Fatalf("count = %d label = %q, want 213 and %q", n, label, scoreUnknown)
	}
	if note == "" {
		t.Fatal("no note explaining that the number is a floor")
	}
}

func TestEndpointCountUsesSourceWhenPresent(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src", "app")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "package app\n\nfunc wire(g *Gateway, mux *http.ServeMux) {\n\tg.regAPI(mux, \"/api/a\", h)\n\tg.regAPI(mux, \"/api/b\", h)\n\tmux.HandleFunc(\"/api/c\", h)\n}\n"
	if err := os.WriteFile(filepath.Join(src, "routes.go"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "zaynox")
	if err := os.WriteFile(exe, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	n, label, _, scan := endpointCount(exe, 1)
	if !scan.Found {
		t.Fatalf("source next to the binary was not found: %+v", scan)
	}
	if n != 3 {
		t.Fatalf("count = %d, want 3 (one regAPI pair plus one HandleFunc)", n)
	}
	if label != "من مسح السورس" {
		t.Fatalf("label = %q", label)
	}
}
