package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStreamCUploadTextAndSearch(t *testing.T) {
	g := testGW(t)
	code, out := scPost(t, g, "/api/uploads", map[string]any{
		"project": "up1",
		"name":    "error.txt",
		"text":    "خطأ في الاتصال بالسيرفر: ECONNREFUSED",
	})
	if code != 200 || out["ok"] != true {
		t.Fatalf("upload: %d %v", code, out)
	}
	rec, _ := out["upload"].(map[string]any)
	path, _ := rec["path"].(string)
	if path == "" {
		t.Fatalf("no saved path: %v", out)
	}
	if !strings.HasPrefix(path, filepath.Join(g.P.Data(), "uploads", "up1")) {
		t.Fatalf("file saved outside the uploads folder: %s", path)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("saved file missing: %v", err)
	}
	code, out = scGet(t, g, "/api/uploads?project=up1&q=econnrefused")
	if code != 200 || out["count"] != float64(1) {
		t.Fatalf("search: %d %v", code, out)
	}
	code, out = scGet(t, g, "/api/uploads?project=up1&q=حاجة_مش_موجودة")
	if code != 200 || out["count"] != float64(0) {
		t.Fatalf("search miss: %d %v", code, out)
	}
}

func TestStreamCUploadNameIsSafe(t *testing.T) {
	if got := scSafeUploadName("../../etc/passwd"); strings.Contains(got, "/") || strings.Contains(got, "..") {
		t.Fatalf("name not sanitised: %q", got)
	}
	if got := scSafeUploadName(""); got == "" {
		t.Fatal("empty name should fall back to a default")
	}
	g := testGW(t)
	code, out := scPost(t, g, "/api/uploads", map[string]any{"project": "up2", "name": "../evil.txt", "text": "x"})
	if code != 200 {
		t.Fatalf("upload: %d %v", code, out)
	}
	rec, _ := out["upload"].(map[string]any)
	path, _ := rec["path"].(string)
	clean := filepath.Clean(path)
	if !strings.HasPrefix(clean, filepath.Join(g.P.Data(), "uploads", "up2")) {
		t.Fatalf("traversal escaped the uploads folder: %s", clean)
	}
}

func TestStreamCUploadRejectsEmpty(t *testing.T) {
	g := testGW(t)
	code, _ := scPost(t, g, "/api/uploads", map[string]any{"project": "up3", "name": "a.txt", "text": ""})
	if code != 400 {
		t.Fatalf("empty upload should be refused, code = %d", code)
	}
}
