package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStreamCPatchParseAndApply(t *testing.T) {
	reply := "هعمل التعديلات دي:\n\n```\n*** Begin Patch\n*** Add File: notes.txt\n+سطر أول\n+سطر تاني\n*** Update File: main.go\n@@\n func main() {\n-	println(\"قديم\")\n+	println(\"جديد\")\n }\n*** Delete File: old.txt\n*** End Patch\n```\n\nبعد كده نكمل."
	ops, err := scParsePatch(reply)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(ops) != 3 {
		t.Fatalf("expected 3 ops, got %d", len(ops))
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {\n\tprintln(\"قديم\")\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "old.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := scApplyPatch(dir, ops)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(res) != 3 {
		t.Fatalf("expected 3 results, got %d", len(res))
	}
	if got := scRead(t, filepath.Join(dir, "notes.txt")); got != "سطر أول\nسطر تاني\n" {
		t.Fatalf("added file = %q", got)
	}
	if got := scRead(t, filepath.Join(dir, "main.go")); !strings.Contains(got, `println("جديد")`) {
		t.Fatalf("update not applied: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "old.txt")); !os.IsNotExist(err) {
		t.Fatal("deleted file still there")
	}
}

func TestStreamCPatchRejectsEscape(t *testing.T) {
	dir := t.TempDir()
	ops := []scPatchOp{{Kind: "add", Path: "../outside.txt", Lines: []string{"bad"}}}
	if _, err := scApplyPatch(dir, ops); err == nil {
		t.Fatal("expected refusal for a path outside the project")
	}
	ops = []scPatchOp{{Kind: "add", Path: "/etc/passwd", Lines: []string{"bad"}}}
	if _, err := scApplyPatch(dir, ops); err == nil {
		t.Fatal("expected refusal for an absolute path")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "outside.txt")); !os.IsNotExist(err) {
		t.Fatal("file outside the project was written")
	}
}

func TestStreamCPatchMismatchWritesNothing(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("one\ntwo\n"), 0o644)
	ops := []scPatchOp{
		{Kind: "add", Path: "b.go", Lines: []string{"new file"}},
		{Kind: "update", Path: "a.go", Hunks: []scPatchHunk{{Old: []string{"three"}, New: []string{"four"}}}},
	}
	if _, err := scApplyPatch(dir, ops); err == nil {
		t.Fatal("expected mismatch error")
	}
	if _, err := os.Stat(filepath.Join(dir, "b.go")); !os.IsNotExist(err) {
		t.Fatal("a failed patch still wrote another file")
	}
}

func TestStreamCPatchHandlerRejectsBadProject(t *testing.T) {
	g := testGW(t)
	code, out := scPost(t, g, "/api/patch/apply", map[string]any{"project": "../etc", "patch": "*** Begin Patch\n*** End Patch"})
	if code != 400 {
		t.Fatalf("code = %d, body = %v", code, out)
	}
}
