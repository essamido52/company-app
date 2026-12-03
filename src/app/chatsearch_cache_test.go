package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The chat search index used to be rebuilt from the session files on every
// search. These tests pin the cache: it is reused while the files are unchanged,
// and it is thrown away the moment a session is added or edited.

func seedChat(t *testing.T, g *Gateway, id, text string) *chat2Session {
	t.Helper()
	s := &chat2Session{ID: id, Title: "جلسة " + id, Ts: "2026-12-01T10:00:00Z", Msgs: []chat2Msg{
		{Who: "user", Text: text, Ts: "2026-12-01T10:00:00Z"},
	}}
	if err := g.chat2Save(s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestChatSearchCacheReusedWhenFilesUnchanged(t *testing.T) {
	g := testGW(t)
	seedChat(t, g, "c1", "صفحة تسجيل دخول")
	seedChat(t, g, "c2", "صفحة تسجيل خروج")

	docs1, sess1 := g.chatSearchDocs()
	if sess1 != 2 || len(docs1) != 2 {
		t.Fatalf("first build: sessions=%d docs=%d", sess1, len(docs1))
	}
	if g.chatIdxBuilds != 1 {
		t.Fatalf("builds after first call = %d, want 1", g.chatIdxBuilds)
	}

	for i := 0; i < 5; i++ {
		docs2, sess2 := g.chatSearchDocs()
		if len(docs2) != len(docs1) || sess2 != sess1 {
			t.Fatalf("cached call %d returned sessions=%d docs=%d", i, sess2, len(docs2))
		}
	}
	if g.chatIdxBuilds != 1 {
		t.Fatalf("the index was rebuilt %d times while nothing changed", g.chatIdxBuilds)
	}
	if g.chatIdxHits != 5 {
		t.Fatalf("cache hits = %d, want 5", g.chatIdxHits)
	}
}

func TestChatSearchCacheSeesNewSession(t *testing.T) {
	g := testGW(t)
	seedChat(t, g, "c1", "صفحة تسجيل دخول")
	if _, sess := g.chatSearchDocs(); sess != 1 {
		t.Fatalf("sessions = %d, want 1", sess)
	}
	seedChat(t, g, "c2", "تقرير المشروع النهائي")
	docs, sess := g.chatSearchDocs()
	if sess != 2 || len(docs) != 2 {
		t.Fatalf("after adding a session: sessions=%d docs=%d, want 2 and 2", sess, len(docs))
	}
	if g.chatIdxBuilds != 2 {
		t.Fatalf("builds = %d, want 2", g.chatIdxBuilds)
	}
	hits := chatSearch(docs, "تقرير", 5)
	if len(hits) != 1 || hits[0].Session != "c2" {
		t.Fatalf("the new session is not searchable: %+v", hits)
	}
}

func TestChatSearchCacheSeesEditedSession(t *testing.T) {
	g := testGW(t)
	s := seedChat(t, g, "c1", "صفحة تسجيل دخول")
	if _, sess := g.chatSearchDocs(); sess != 1 {
		t.Fatalf("sessions = %d", sess)
	}
	s.Msgs = append(s.Msgs, chat2Msg{Who: "user", Text: "وكمان الفاتورة الضريبية", Ts: "2026-12-01T11:00:00Z"})
	if err := g.chat2Save(s); err != nil {
		t.Fatal(err)
	}
	docs, _ := g.chatSearchDocs()
	hits := chatSearch(docs, "الفاتورة", 5)
	if len(hits) != 1 {
		t.Fatalf("the edited session is not searchable, hits=%+v (builds=%d)", hits, g.chatIdxBuilds)
	}
	if g.chatIdxBuilds != 2 {
		t.Fatalf("builds = %d, want 2", g.chatIdxBuilds)
	}
}

func TestChatSearchCacheExpiresOnAge(t *testing.T) {
	g := testGW(t)
	seedChat(t, g, "c1", "صفحة تسجيل")
	g.chatSearchDocs()
	g.chatIdxMu.Lock()
	g.chatIdxAt = g.now().Add(-chatSearchCacheMaxAge - time.Minute)
	g.chatIdxMu.Unlock()
	g.chatSearchDocs()
	if g.chatIdxBuilds != 2 {
		t.Fatalf("an old index was not rebuilt: builds=%d", g.chatIdxBuilds)
	}
}

// TestChatSearchCacheFasterThanRebuild measures what the cache is for: the same
// search, once cold and once warm, on a realistic number of sessions.
func TestChatSearchCacheFasterThanRebuild(t *testing.T) {
	g := testGW(t)
	body := "عايز صفحة تسجيل دخول بكلمة سر و validation للايميل، وبعدها تقرير بالمشروع كله وكل التفاصيل"
	for i := 0; i < 60; i++ {
		s := &chat2Session{ID: "s" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Title: "جلسة", Ts: "2026-12-01T10:00:00Z"}
		for j := 0; j < 20; j++ {
			s.Msgs = append(s.Msgs, chat2Msg{Who: "user", Text: body, Ts: "2026-12-01T10:00:00Z"})
		}
		if err := g.chat2Save(s); err != nil {
			t.Fatal(err)
		}
	}
	cold := time.Now()
	docs, _ := g.chatSearchDocs()
	_ = chatSearch(docs, "تسجيل", 20)
	coldMs := time.Since(cold).Milliseconds()

	warm := time.Now()
	for i := 0; i < 20; i++ {
		d, _ := g.chatSearchDocs()
		_ = chatSearch(d, "تسجيل", 20)
	}
	warmMs := time.Since(warm).Milliseconds() / 20

	t.Logf("cold %d ms, warm %d ms per search over %d messages", coldMs, warmMs, len(docs))
	if warmMs >= coldMs {
		t.Fatalf("warm search (%d ms) is not faster than the cold one (%d ms)", warmMs, coldMs)
	}
	if _, err := os.Stat(filepath.Join(g.chatsDir())); err != nil {
		t.Fatalf("chats dir missing: %v", err)
	}
}
