package app

import (
	"strings"
	"testing"
)

func TestStreamCFilePickerBundle(t *testing.T) {
	g := testGW(t)
	dir := scProject(t, g, "pickproj", map[string]string{
		"a.go":       "package main\n",
		"sub/b.txt":  "ملف فرعي\n",
		"secret.txt": "مش مختار\n",
	})
	bundle, bad, bytes := scPickBundle(dir, []string{"a.go", "sub/b.txt"})
	if bytes <= 0 || len(bad) != 0 {
		t.Fatalf("bundle bytes = %d, bad = %v", bytes, bad)
	}
	if !strings.Contains(bundle, "=== ملف: a.go ===") || !strings.Contains(bundle, "ملف فرعي") {
		t.Fatalf("bundle:\n%s", bundle)
	}
	if strings.Contains(bundle, "مش مختار") {
		t.Fatal("an unselected file leaked into the bundle")
	}
}

func TestStreamCFilePickerRejectsEscape(t *testing.T) {
	g := testGW(t)
	dir := scProject(t, g, "pick2", map[string]string{"ok.txt": "x"})
	good, bad := scValidatePicks(dir, []string{"ok.txt", "../outside.txt", "/etc/passwd", "missing.txt"})
	if len(good) != 1 || good[0] != "ok.txt" {
		t.Fatalf("good = %v", good)
	}
	if len(bad) != 3 {
		t.Fatalf("bad = %v", bad)
	}
}

func TestStreamCFilePickerHandler(t *testing.T) {
	g := testGW(t)
	scProject(t, g, "pick3", map[string]string{"a.txt": "نص الملف\n"})
	code, out := scPost(t, g, "/api/filepicker", map[string]any{"project": "pick3", "paths": []string{"a.txt", "../x"}})
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	if out["bytes"].(float64) <= 0 {
		t.Fatalf("no bundle: %v", out)
	}
	code, out = scGet(t, g, "/api/filepicker?project=pick3")
	if code != 200 {
		t.Fatalf("get code = %d", code)
	}
	if !strings.Contains(out["bundle"].(string), "نص الملف") {
		t.Fatalf("bundle = %v", out["bundle"])
	}
	code, out = scPost(t, g, "/api/filepicker", map[string]any{"project": "pick3", "paths": []string{"../nope.txt"}})
	if code != 200 || out["ok"] != false {
		t.Fatalf("all-bad selection should be reported: %d %v", code, out)
	}
}
