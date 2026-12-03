package app

// Tests for stream H4 mentions (@file, @folder, @url, @diff). Every test is
// named TestH4... so one -run pattern covers the whole stream.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func h4Mux(g *Gateway) *http.ServeMux {
	mux := http.NewServeMux()
	g.registerH4(mux)
	return mux
}

func h4Post(t *testing.T, g *Gateway, path string, body any) (int, map[string]any) {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1"+path, strings.NewReader(string(b)))
	r.RemoteAddr = "127.0.0.1:5555"
	w := httptest.NewRecorder()
	h4Mux(g).ServeHTTP(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestH4ParseMentions(t *testing.T) {
	ms := h4ParseMentions(`شوف @file app/main.go و @folder:config و @url https://ar.wikipedia.org/wiki/غو و @diff fix.patch و @file "docs/my notes.txt" وسلام @bob`)
	want := []h4Mention{
		{Kind: "file", Value: "app/main.go"},
		{Kind: "folder", Value: "config"},
		{Kind: "url", Value: "https://ar.wikipedia.org/wiki/غو"},
		{Kind: "diff", Value: "fix.patch"},
		{Kind: "file", Value: "docs/my notes.txt"},
	}
	if len(ms) != len(want) {
		t.Fatalf("got %d mentions %+v, want %d", len(ms), ms, len(want))
	}
	for i, m := range ms {
		if m.Kind != want[i].Kind || m.Value != want[i].Value {
			t.Fatalf("mention %d = %+v, want %+v", i, m, want[i])
		}
	}
	// same mention twice collapses to one
	if got := h4ParseMentions("@file a.go @file a.go"); len(got) != 1 {
		t.Fatalf("dedupe failed: %+v", got)
	}
	// unknown @word is left alone
	if got := h4ParseMentions("يا @mo ازيك"); len(got) != 0 {
		t.Fatalf("@mo should not parse: %+v", got)
	}
}

func TestH4MentionsParseHandler(t *testing.T) {
	g := testGW(t)
	scProject(t, g, "demo", map[string]string{
		"main.go":     "package main\n",
		"fix.diff":    "--- a/x\n+++ b/x\n",
		"docs/a.md":   "# a\n",
		"docs/b.md":   "# b\n",
		"docs/c/d.md": "# d\n",
	})
	code, out := h4Post(t, g, "/api/mentions/parse", map[string]string{
		"text":    "راجع @file main.go و @folder docs و @diff fix.diff و @url https://example.com/x و @file ghost.go",
		"project": "demo",
	})
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	if out["ok"] != true {
		t.Fatalf("out = %v", out)
	}
	ms, _ := out["mentions"].([]any)
	if len(ms) != 5 {
		t.Fatalf("mentions = %v", out["mentions"])
	}
	byVal := map[string]map[string]any{}
	for _, m := range ms {
		mm, _ := m.(map[string]any)
		byVal[mm["value"].(string)] = mm
	}
	if byVal["main.go"]["status"] != "ok" {
		t.Fatalf("main.go = %v", byVal["main.go"])
	}
	if byVal["ghost.go"]["status"] != "missing" || byVal["ghost.go"]["hint"] == nil {
		t.Fatalf("ghost.go should be a neutral missing hint: %v", byVal["ghost.go"])
	}
	if byVal["docs"]["status"] != "ok" {
		t.Fatalf("docs = %v", byVal["docs"])
	}
	ctx, _ := out["context"].(string)
	for _, want := range []string{"=== @file main.go ===", "package main", "docs/a.md", "docs/b.md", "docs/c/d.md", "=== @diff fix.diff ===", "+++ b/x", "=== @url https://example.com/x ==="} {
		if !strings.Contains(ctx, want) {
			t.Fatalf("context missing %q:\n%s", want, ctx)
		}
	}
	if out["capped"] != false {
		t.Fatalf("capped = %v", out["capped"])
	}
}

func TestH4MentionsRejectEscapeAndBadProject(t *testing.T) {
	g := testGW(t)
	scProject(t, g, "demo", map[string]string{"main.go": "package main\n"})
	secret := filepath.Join(g.P.Root, "projects", "secret.txt")
	if err := os.WriteFile(secret, []byte("سر"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, out := h4Post(t, g, "/api/mentions/parse", map[string]string{
		"text":    "@file ../secret.txt",
		"project": "demo",
	})
	ms, _ := out["mentions"].([]any)
	m0, _ := ms[0].(map[string]any)
	if m0["status"] != "invalid" {
		t.Fatalf("escape should be invalid: %v", m0)
	}
	if ctx, _ := out["context"].(string); strings.Contains(ctx, "سر") {
		t.Fatal("escaped file leaked into context")
	}
	_, out = h4Post(t, g, "/api/mentions/parse", map[string]string{"text": "@file a.go", "project": "bad name!"})
	if out["ok"] != false || out["hint"] == nil {
		t.Fatalf("bad project should be a neutral hint: %v", out)
	}
	_, out = h4Post(t, g, "/api/mentions/parse", map[string]string{"text": "مفيش mentions هنا", "project": "demo"})
	if out["ok"] != false || out["hint"] == nil {
		t.Fatalf("no mentions should be a neutral hint: %v", out)
	}
}

func TestH4MentionContextCap(t *testing.T) {
	big := strings.Repeat("ك", h4EntryCap+500)
	var entries []h4CtxEntry
	for i := 0; i < 5; i++ {
		entries = append(entries, h4CtxEntry{Label: "@file big" + string(rune('a'+i)) + ".txt", Body: big})
	}
	block, capped := h4BuildContext(entries)
	if !capped {
		t.Fatal("should report capped")
	}
	if utf8.RuneCountInString(block) > h4MentionCap {
		t.Fatalf("block = %d chars, cap = %d", utf8.RuneCountInString(block), h4MentionCap)
	}
	if _, capped := h4BuildContext(nil); capped {
		t.Fatal("empty entries must not cap")
	}
}

func TestH4MentionsGetSafe(t *testing.T) {
	g := testGW(t)
	w := httptest.NewRecorder()
	h4Mux(g).ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1/api/mentions/parse", nil))
	if w.Code >= 500 {
		t.Fatalf("bare GET = %d", w.Code)
	}
}
