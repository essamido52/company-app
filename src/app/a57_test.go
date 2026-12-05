package app

// 57: the live build view. The preview route already served the project's own
// index.html; what was missing is watching it at real device widths and having it
// refresh by itself while the build is still writing files. These tests cover the
// server side of the preview and guard the two controls that make it live, while
// the browser check proves the controls actually work on screen.

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func previewProject(t *testing.T, g *Gateway, name string) {
	t.Helper()
	root := filepath.Join(g.P.Root, "projects", name)
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("<h1>live-marker</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "app.css"), []byte("body{color:red}"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPreviewServesProjectAndItsAssets(t *testing.T) {
	g := testGW(t)
	previewProject(t, g, "pv")
	for _, path := range []string{"/preview/pv/", "/preview/pv/index.html"} {
		r := localReq("GET", "http://127.0.0.1"+path, nil)
		r.Header.Set("X-Owner-Token", g.ownerToken)
		w := httptest.NewRecorder()
		g.Handler().ServeHTTP(w, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "live-marker") {
			t.Fatalf("%s must serve the project page, got %d", path, w.Code)
		}
	}
	r := localReq("GET", "http://127.0.0.1/preview/pv/sub/app.css", nil)
	r.Header.Set("X-Owner-Token", g.ownerToken)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "color:red") {
		t.Fatalf("a nested asset must be served too, got %d", w.Code)
	}
}

// The two controls that make the preview live: the device frames and the refresh
// that keeps reloading while the build writes files. If either disappears from the
// page, the item is no longer built even if the browser check is deleted with it.
func TestPreviewHasDeviceFramesAndLiveRefresh(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("ui", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{"id=\"pv-phone\"", "id=\"pv-tab\"", "id=\"pv-desk\"", "id=\"pv-live\"", "function pvLive()", "function pvSize(", "_pv="} {
		if !strings.Contains(s, want) {
			t.Fatalf("the preview page lost %q, so the live device view is no longer built", want)
		}
	}
	if !strings.Contains(s, "onclick=\"pvSize(390,this)\"") || !strings.Contains(s, "onclick=\"pvLive()\"") {
		t.Fatal("the device and live buttons must be wired to their functions")
	}
}
