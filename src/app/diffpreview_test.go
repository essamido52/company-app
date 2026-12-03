package app

import (
	"strings"
	"testing"
)

func TestStreamCDiffUnified(t *testing.T) {
	before := "line one\nline two\nline three\n"
	after := "line one\nline two changed\nline three\n"
	diff := scUnifiedDiff("a.txt", before, after, 1)
	if !strings.Contains(diff, "--- a/a.txt") || !strings.Contains(diff, "+++ b/a.txt") {
		t.Fatalf("missing header:\n%s", diff)
	}
	if !strings.Contains(diff, "-line two") || !strings.Contains(diff, "+line two changed") {
		t.Fatalf("missing change lines:\n%s", diff)
	}
	if scUnifiedDiff("a.txt", before, before, 1) != "" {
		t.Fatal("identical content should give an empty diff")
	}
	added, removed := scDiffCounts(diff)
	if added != 1 || removed != 1 {
		t.Fatalf("counts = %d/%d", added, removed)
	}
}

func TestStreamCDiffApplyUndo(t *testing.T) {
	g := testGW(t)
	dir := scProject(t, g, "diffproj", map[string]string{"a.txt": "old\n"})
	code, out := scPost(t, g, "/api/diff/apply", map[string]any{"project": "diffproj", "path": "a.txt", "content": "new\n"})
	if code != 200 {
		t.Fatalf("apply code = %d, %v", code, out)
	}
	if got := scRead(t, dir+"/a.txt"); got != "new\n" {
		t.Fatalf("file = %q", got)
	}
	code, out = scPost(t, g, "/api/diff/undo", map[string]any{"project": "diffproj", "path": "a.txt"})
	if code != 200 {
		t.Fatalf("undo code = %d, %v", code, out)
	}
	if got := scRead(t, dir+"/a.txt"); got != "old\n" {
		t.Fatalf("after undo = %q", got)
	}
	code, _ = scPost(t, g, "/api/diff/undo", map[string]any{"project": "diffproj", "path": "a.txt"})
	if code != 400 {
		t.Fatalf("second undo should say there is nothing to undo, got %d", code)
	}
}

func TestStreamCDiffPreviewNoWrite(t *testing.T) {
	g := testGW(t)
	dir := scProject(t, g, "preview", map[string]string{"b.txt": "keep\n"})
	code, out := scPost(t, g, "/api/diff/preview", map[string]any{"project": "preview", "path": "b.txt", "content": "changed\n"})
	if code != 200 {
		t.Fatalf("preview code = %d, %v", code, out)
	}
	if got := scRead(t, dir+"/b.txt"); got != "keep\n" {
		t.Fatal("preview must not write the file")
	}
	if out["changed"] != true {
		t.Fatalf("preview did not report a change: %v", out)
	}
}
