package app

import (
	"strings"
	"testing"
)

func TestStreamCNotesAppendAndReplace(t *testing.T) {
	g := testGW(t)
	code, out := scPost(t, g, "/api/notes", map[string]any{"project": "noteproj", "text": "أول سطر"})
	if code != 200 || out["ok"] != true {
		t.Fatalf("first write: %d %v", code, out)
	}
	code, out = scPost(t, g, "/api/notes", map[string]any{"project": "noteproj", "text": "تاني سطر"})
	if code != 200 {
		t.Fatalf("second write: %d %v", code, out)
	}
	content, _ := out["content"].(string)
	if !strings.Contains(content, "أول سطر") || !strings.Contains(content, "تاني سطر") {
		t.Fatalf("append lost text: %q", content)
	}
	code, out = scPost(t, g, "/api/notes", map[string]any{"project": "noteproj", "text": "بس كده", "mode": "replace"})
	if code != 200 {
		t.Fatalf("replace: %d %v", code, out)
	}
	content, _ = out["content"].(string)
	if strings.Contains(content, "أول سطر") || content != "بس كده" {
		t.Fatalf("replace kept old text: %q", content)
	}
	code, out = scGet(t, g, "/api/notes?project=noteproj")
	if code != 200 || out["content"] != "بس كده" {
		t.Fatalf("read: %d %v", code, out)
	}
}

func TestStreamCNotesMissingProject(t *testing.T) {
	g := testGW(t)
	code, out := scGet(t, g, "/api/notes?project=ghost")
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	if out["hint"] == nil {
		t.Fatalf("missing notes should give a neutral hint: %v", out)
	}
	code, _ = scPost(t, g, "/api/notes", map[string]any{"project": "a b", "text": "x"})
	if code != 400 {
		t.Fatalf("bad project name should be refused, code = %d", code)
	}
}
