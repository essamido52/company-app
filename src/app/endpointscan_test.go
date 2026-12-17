package app

import (
	"os"
	"path/filepath"
	"strings"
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

func TestEndpointCountUsesManifestWhenNoSource(t *testing.T) {
	exe := filepath.Join(t.TempDir(), exeName("zaynox"))
	if err := os.WriteFile(exe, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	n, label, note, scan := endpointCount(exe, 213)
	if scan.Root != "routes_manifest.txt" {
		t.Fatalf("expected the embedded manifest to answer, got %+v", scan)
	}
	if n != len(manifestRoutes()) || label != "من قايمة مدمجة" {
		t.Fatalf("count = %d label = %q, want %d and the manifest label", n, label, len(manifestRoutes()))
	}
	if note == "" {
		t.Fatal("no note explaining where the number came from")
	}
}

func TestEndpointCountFallsBackToMinimum(t *testing.T) {
	saved := routesManifest
	routesManifest = ""
	defer func() { routesManifest = saved }()
	exe := filepath.Join(t.TempDir(), exeName("zaynox"))
	if err := os.WriteFile(exe, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	n, label, note, scan := endpointCount(exe, 213)
	if scan.Found {
		t.Fatalf("scan claims to have found something with no source and no manifest: %+v", scan)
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
	exe := filepath.Join(dir, exeName("zaynox"))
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

// TestRoutesManifestMatchesSource keeps the embedded route list honest: it
// regenerates the list from the source and fails when the two drift apart, so a
// released build can never carry a stale endpoint count.
func TestRoutesManifestMatchesSource(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Skip("ENV-SKIP: source not present next to the tests")
	}
	found := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		// z259: ملفات القوالب فيها مسارات المشاريع اللي بتتولّد، مش مسارات برنامجنا.
		if strings.HasPrefix(f, "templates") {
			continue
		}
		b, rerr := os.ReadFile(f)
		if rerr != nil {
			t.Fatal(rerr)
		}
		for _, m := range endpointRouteRe.FindAllStringSubmatch(string(b), -1) {
			if len(m) > 1 {
				found[m[1]] = true
			}
		}
	}
	embedded := map[string]bool{}
	for _, p := range manifestRoutes() {
		embedded[p] = true
	}
	var missing, extra []string
	for p := range found {
		if !embedded[p] {
			missing = append(missing, p)
		}
	}
	for p := range embedded {
		if !found[p] {
			extra = append(extra, p)
		}
	}
	if len(missing) > 0 || len(extra) > 0 {
		t.Fatalf("routes_manifest.txt is out of date: %d routes missing (%v), %d stale (%v)", len(missing), missing, len(extra), extra)
	}
}

func TestManifestRoutesReadable(t *testing.T) {
	list := manifestRoutes()
	if len(list) < 100 {
		t.Fatalf("embedded manifest has %d routes, want the real list", len(list))
	}
	for _, p := range list {
		if !strings.HasPrefix(p, "/") {
			t.Fatalf("bad route in the manifest: %q", p)
		}
	}
}
