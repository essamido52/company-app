package app

import (
	"testing"
)

// Chat search follows the same prefix rule as project search: a typed beginning
// of a word finds the message, and the Arabic definite article is optional.

func TestChatSearchPrefixFindsWord(t *testing.T) {
	g := testGW(t)
	seedChat(t, g, "p1", "عايز صفحة تسجيل دخول بكلمة سر")
	seedChat(t, g, "p2", "تقرير المشروع النهائي جاهز")
	docs, _ := g.chatSearchDocs()

	cases := []struct {
		q    string
		want string
	}{
		{"تسجي", "p1"},    // the beginning of تسجيل
		{"التسجيل", "p1"}, // with the article, which the message does not carry
		{"المشرو", "p2"},  // the beginning of المشروع
		{"تقرير", "p2"},   // the whole word still works
	}
	for _, c := range cases {
		hits := chatSearch(docs, c.q, 5)
		if len(hits) == 0 {
			t.Fatalf("%q found nothing", c.q)
		}
		if hits[0].Session != c.want {
			t.Fatalf("%q: top hit = %s, want %s", c.q, hits[0].Session, c.want)
		}
	}
}

func TestChatSearchPrefixIgnoresTwoLetters(t *testing.T) {
	g := testGW(t)
	seedChat(t, g, "p1", "عايز صفحة تسجيل دخول")
	docs, _ := g.chatSearchDocs()
	if hits := chatSearch(docs, "ال", 5); len(hits) != 0 {
		t.Fatalf("a two-letter query matched %d messages", len(hits))
	}
}

func TestChatPrefixHitsHelper(t *testing.T) {
	tokens := map[string]int{"التسجيل": 2, "تسجيل": 1, "خروج": 1}
	if n, ok := chatPrefixHits(tokens, "تسجي"); !ok || n != 3 {
		t.Fatalf("prefix تسجي = %v,%v want 3,true", n, ok)
	}
	if n, ok := chatPrefixHits(tokens, "خرو"); !ok || n != 1 {
		t.Fatalf("prefix خرو = %v,%v want 1,true", n, ok)
	}
	if _, ok := chatPrefixHits(tokens, "خش"); ok {
		t.Fatal("a prefix that matches nothing reported a hit")
	}
	if _, ok := chatPrefixHits(tokens, "ال"); ok {
		t.Fatal("a two-letter prefix was accepted")
	}
}
