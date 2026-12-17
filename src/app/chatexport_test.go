package app

import (
	"os"
	"strings"
	"testing"
)

func TestStreamCChatMarkdown(t *testing.T) {
	md := scChatMarkdown("p1", []scChatRow{
		{Who: "user", Text: "اعمل دالة add", TS: "2026-12-03 10:00"},
		{Who: "company", Text: "```go\nfunc add(a, b int) int { return a + b }\n```", TS: "2026-12-03 10:01"},
	})
	if !strings.Contains(md, "# محادثة المشروع: p1") {
		t.Fatalf("missing title:\n%s", md)
	}
	if !strings.Contains(md, "**أنا**") || !strings.Contains(md, "**الشركة**") {
		t.Fatalf("speakers missing:\n%s", md)
	}
	if !strings.Contains(md, "func add(a, b int) int") {
		t.Fatalf("code lost:\n%s", md)
	}
	if !strings.Contains(scChatMarkdown("empty", nil), "مفيش رسايل") {
		t.Fatal("empty chat should say so")
	}
}

func TestStreamCChatExportHandler(t *testing.T) {
	g := testGW(t)
	code, out := scPost(t, g, "/api/chat/export-md", map[string]any{"project": "expproj"})
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	if out["ok"] == false && out["hint"] == nil {
		t.Fatalf("without memory it must explain itself: %v", out)
	}
	mem, err := OpenMemory(t.TempDir())
	if err != nil {
		t.Skipf("ENV-SKIP: memory غير متاح هنا: %v", err)
	}
	defer mem.Close()
	g.Mem = mem
	if _, err := mem.DB.Exec(`INSERT INTO chat_msgs(project,ts,who,text) VALUES(?,?,?,?)`, "expproj", "2026-12-03T10:00:00Z", "user", "اعمل حاجة"); err != nil {
		t.Fatal(err)
	}
	code, out = scPost(t, g, "/api/chat/export-md", map[string]any{"project": "expproj"})
	if code != 200 || out["ok"] != true {
		t.Fatalf("export: %d %v", code, out)
	}
	path, _ := out["path"].(string)
	if path == "" {
		t.Fatalf("no path: %v", out)
	}
	if !strings.Contains(scRead(t, path), "اعمل حاجة") {
		t.Fatal("exported file does not hold the message")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("export file missing: %v", err)
	}
}
