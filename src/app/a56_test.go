package app

// A18 group A (parent's order, Dec 4): the approved UI add-ons get wired into
// the pages. The page tests assert the real route string and handler are in
// ui/index.html (the served page); the chat-edit test drives the real endpoint.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func uiIndex(t *testing.T) string {
	t.Helper()
	// z235: نص موحّد النهايات، عشان المقارنات تعدي على ويندوز (CRLF) زي لينكس
	return readRepoText(t, "ui", "index.html")
}

func uiWant(t *testing.T, s string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(s, w) {
			t.Fatalf("ui/index.html misses %q", w)
		}
	}
}

func TestErrorExplainScreenOnTheErrorsPage(t *testing.T) {
	uiWant(t, uiIndex(t), "/api/clipboard/analyze", "errExplain()", `id="eex"`, "اشرحلي الخطأ بالعربي")
}

func TestCodeBlocksRenderWithACopyButton(t *testing.T) {
	uiWant(t, uiIndex(t), "copyCode(this)", `class="codebox"`, "clipboard.writeText")
}

func TestTokenCounterSitsUnderTheChatInput(t *testing.T) {
	uiWant(t, uiIndex(t), `id="ctok"`, "/api/context/meter", "tokCount", "setTimeout(tokCount,400)")
}

func TestFontSizeIsSavedReadAndApplied(t *testing.T) {
	uiWant(t, uiIndex(t), "/api/uiprefs", "fontSizeSet", "body.style.fontSize", "loadUIPrefs()")
}

func TestAlertSoundsAreSetAndPlayed(t *testing.T) {
	uiWant(t, uiIndex(t), "/api/d/sounds/set", "sndSet()", "AudioContext", "SND.on_done", "SND.on_error", "loadSounds()")
}

func TestShortcutsScreenInSettings(t *testing.T) {
	uiWant(t, uiIndex(t), "/api/d/shortcuts'", "/api/d/shortcuts/set", "shcShow()", `id="shc"`)
}

func TestPinsAndEditButtonsInTheChatPage(t *testing.T) {
	uiWant(t, uiIndex(t), "/api/pins", "/api/chat/edit", "pinMsg(", "editMsg(", "pinsToggle()")
}

func chatEditCall(t *testing.T, g *Gateway, body string) (int, map[string]any) {
	t.Helper()
	mux := http.NewServeMux()
	g.registerChatEdit(mux)
	r := httptest.NewRequest("POST", "http://127.0.0.1/api/chat/edit", strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:5555"
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestChatEditCutsTheTailAndKeepsASnapshot(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(g.P.Root, "projects", "p1"), 0o755)
	g.addChat("p1", "user", "الأولى")
	g.addChat("p1", "company", "رد واحد")
	g.addChat("p1", "user", "التانية")
	g.addChat("p1", "company", "رد اتنين")

	code, out := chatEditCall(t, g, `{"project":"p1","index":0,"text":"الأولى المعدلة"}`)
	if code != 200 || out["ok"] != true {
		t.Fatalf("edit must succeed: %d %v", code, out)
	}
	if out["resend"] != "الأولى المعدلة" {
		t.Fatalf("the edited text comes back for the resend: %v", out["resend"])
	}
	rows := g.chatMsgRows("p1")
	if len(rows) != 0 {
		t.Fatalf("the message and the tail must be cut for the resend, got %d rows: %+v", len(rows), rows)
	}
	// the UI resends the edited text through the normal path, once
	g.addChat("p1", "user", out["resend"].(string))
	rows = g.chatMsgRows("p1")
	if len(rows) != 1 || rows[0].Text != "الأولى المعدلة" {
		t.Fatalf("after the resend the edited message is the last one, once: %+v", rows)
	}
	snap, _ := out["snapshot"].(string)
	if snap == "" {
		t.Fatal("a snapshot name must come back")
	}
	b, err := os.ReadFile(filepath.Join(g.P.Data(), "chat-undo", snap))
	if err != nil {
		t.Fatalf("the snapshot must be on disk: %v", err)
	}
	for _, kept := range []string{"رد واحد", "التانية", "رد اتنين"} {
		if !strings.Contains(string(b), kept) {
			t.Fatalf("the snapshot must keep %q: %s", kept, b)
		}
	}
}

func TestChatEditRefusesCompanyMessagesAndBadIndexes(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(g.P.Root, "projects", "p1"), 0o755)
	g.addChat("p1", "user", "واحد")
	g.addChat("p1", "company", "رد")

	code, _ := chatEditCall(t, g, `{"project":"p1","index":1,"text":"x"}`)
	if code != 400 {
		t.Fatalf("a company message is not editable: %d", code)
	}
	code, _ = chatEditCall(t, g, `{"project":"p1","index":9,"text":"x"}`)
	if code != 400 {
		t.Fatalf("a missing index is refused: %d", code)
	}
	code, _ = chatEditCall(t, g, `{"project":"p1","index":0,"text":""}`)
	if code != 400 {
		t.Fatalf("empty text is refused: %d", code)
	}
	if rows := g.chatMsgRows("p1"); len(rows) != 2 {
		t.Fatalf("nothing may change on a refused edit: %+v", rows)
	}
}
