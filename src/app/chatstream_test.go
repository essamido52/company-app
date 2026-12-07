package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// D03: الرد لازم يوصل على أجزاء قبل ما يخلص، ويتحفظ في المحادثة في الآخر.
func TestChatStreamsPartialTextBeforeTheReplyEnds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		f, _ := w.(http.Flusher)
		for _, part := range []string{"أول ", "جزء ", "من الرد"} {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", part)
			if f != nil {
				f.Flush()
			}
			time.Sleep(30 * time.Millisecond)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	g := testGW(t)
	g.Tiers = defaultTiers().Rules
	setup(g, []Provider{{ID: "p", BaseURL: srv.URL, Enabled: true}},
		[]Account{{ID: "a1", Provider: "p", Key: "k-1", Enabled: true}},
		map[string][]string{"p": {"gpt-4o"}})
	g.P.Root = t.TempDir()
	mux := http.NewServeMux()
	g.registerChatStream(mux)

	body := `{"Project":"p1","Text":"اعمل حاجة"}`
	req := httptest.NewRequest("POST", "/api/chat/stream", strings.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	out := rec.Body.String()
	if !strings.Contains(out, "أول ") {
		t.Fatalf("الرد مش متبعت على أجزاء: %q", out)
	}
	if !strings.Contains(out, "من الرد") {
		t.Fatalf("آخر جزء مش واصل: %q", out)
	}
	if !strings.Contains(out, "event: done") {
		t.Fatalf("مفيش إشارة إن الرد خلص: %q", out)
	}
	hist := g.chatHistory("p1", 10)
	found := false
	for _, m := range hist {
		if strings.Contains(m.Content, "من الرد") && m.Role != "user" {
			found = true
		}
	}
	if !found {
		t.Fatalf("الرد ماحصلش حفظه في المحادثة: %+v", hist)
	}
}

func TestChatStreamSaysWhyWhenNothingComesBack(t *testing.T) {
	g := testGW(t)
	g.P.Root = t.TempDir()
	mux := http.NewServeMux()
	g.registerChatStream(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/chat/stream", strings.NewReader(`{"Project":"p2","Text":"سلام"}`)))
	if !strings.Contains(rec.Body.String(), "event: error") {
		t.Fatalf("لازم يقول إن مفيش رد: %q", rec.Body.String())
	}
}
