package app

import (
	"strings"
	"testing"
)

func TestStreamCClipboardClassify(t *testing.T) {
	cases := []struct {
		name string
		text string
		kind string
	}{
		{"go panic", "panic: runtime error: invalid memory address\n\ngoroutine 1 [running]:\nmain.go:42 +0x1d", "go-panic"},
		{"python", "Traceback (most recent call last):\n  File \"app.py\", line 12, in <module>\nModuleNotFoundError: No module named 'requests'", "python-traceback"},
		{"node", "TypeError: Cannot read properties of undefined (reading 'id')\n    at server.js:10:5", "node-error"},
		{"port", "Error: listen EADDRINUSE: address already in use :::8080", "port-in-use"},
	}
	for _, c := range cases {
		got := scAnalyzeClipboard(c.text)
		if got.Kind != c.kind {
			t.Fatalf("%s: kind = %q, want %q", c.name, got.Kind, c.kind)
		}
		if got.KeyLine == "" || len(got.Hints) == 0 {
			t.Fatalf("%s: empty analysis %+v", c.name, got)
		}
	}
}

func TestStreamCClipboardFileLine(t *testing.T) {
	res := scAnalyzeClipboard("panic: boom\n\ngoroutine 1 [running]:\nmain.go:42 +0x1d")
	if res.File != "main.go" || res.Line != 42 {
		t.Fatalf("file/line = %q/%d", res.File, res.Line)
	}
}

func TestStreamCClipboardEmpty(t *testing.T) {
	res := scAnalyzeClipboard("   \n ")
	if res.OK {
		t.Fatal("empty text should not be treated as an error")
	}
	if !strings.Contains(res.Summary, "الصق") {
		t.Fatalf("summary = %q", res.Summary)
	}
}

func TestStreamCClipboardHandler(t *testing.T) {
	g := testGW(t)
	code, out := scPost(t, g, "/api/clipboard/analyze", map[string]any{"text": "npm ERR! code ENOENT"})
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	if out["kind"] != "npm-error" {
		t.Fatalf("kind = %v", out["kind"])
	}
}
