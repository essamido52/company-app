package app

// Stream G1: full-text search over the saved chat sessions (bleve-inspired, but
// native: a small tf-idf index built from the session files on disk). Project
// file search already lives in semsearch.go with tf-idf over project files; this
// covers the other half Mo asked for, the conversations themselves.

import (
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
)

type chatSearchHit struct {
	Session string  `json:"session"`
	Title   string  `json:"title"`
	Role    string  `json:"role"`
	When    string  `json:"when,omitempty"`
	Snippet string  `json:"snippet"`
	Score   float64 `json:"score"`
}

type chatSearchDoc struct {
	session string
	title   string
	role    string
	when    string
	text    string
	tokens  map[string]int
	length  int
}

const (
	chatSearchMaxSessions = 400
	chatSearchMaxMsgBytes = 20000
)

// chatSearchDocs reads the session files and turns every message into a document.
func (g *Gateway) chatSearchDocs() ([]chatSearchDoc, int) {
	ents, err := os.ReadDir(g.chatsDir())
	if err != nil {
		return nil, 0
	}
	var docs []chatSearchDoc
	sessions := 0
	for _, e := range ents {
		if sessions >= chatSearchMaxSessions {
			break
		}
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		s, err := g.chat2Load(strings.TrimSuffix(e.Name(), ".json"))
		if err != nil {
			continue
		}
		sessions++
		for _, m := range s.Msgs {
			text := m.Text
			if len(text) > chatSearchMaxMsgBytes {
				text = text[:chatSearchMaxMsgBytes]
			}
			toks := semTokens(text)
			if len(toks) == 0 {
				continue
			}
			counts := map[string]int{}
			for _, t := range toks {
				counts[t]++
			}
			docs = append(docs, chatSearchDoc{session: s.ID, title: s.Title, role: m.Who, when: m.Ts, text: text, tokens: counts, length: len(toks)})
		}
	}
	return docs, sessions
}

// chatSearch ranks documents with tf-idf and returns a short window around the
// first matching word, so the user sees why the message matched.
func chatSearch(docs []chatSearchDoc, q string, limit int) []chatSearchHit {
	terms := semTokens(q)
	if len(terms) == 0 || len(docs) == 0 {
		return nil
	}
	df := map[string]int{}
	for _, d := range docs {
		for _, t := range terms {
			if d.tokens[t] > 0 {
				df[t]++
			}
		}
	}
	n := float64(len(docs))
	var hits []chatSearchHit
	for _, d := range docs {
		score := 0.0
		matched := 0
		for _, t := range terms {
			tf := float64(d.tokens[t])
			if tf == 0 {
				continue
			}
			matched++
			idf := 1.0
			if df[t] > 0 {
				idf = 1 + (n / float64(df[t]))
			}
			score += tf * idf / float64(d.length)
		}
		if matched == 0 {
			continue
		}
		if matched > 1 {
			score *= 1.5
		}
		hits = append(hits, chatSearchHit{Session: d.session, Title: d.title, Role: d.role, When: d.when, Snippet: chatSnippet(d.text, terms), Score: score})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].When > hits[j].When
	})
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

// chatSnippet returns a readable window around the first matching term.
func chatSnippet(text string, terms []string) string {
	lower := strings.ToLower(text)
	at := -1
	for _, t := range terms {
		if i := strings.Index(lower, t); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	if at < 0 {
		at = 0
	}
	start := at - 120
	if start < 0 {
		start = 0
	}
	end := start + 320
	if end > len(text) {
		end = len(text)
	}
	out := strings.Join(strings.Fields(strings.TrimSpace(text[start:end])), " ")
	if start > 0 {
		out = "…" + out
	}
	if end < len(text) {
		out += "…"
	}
	return out
}

func (g *Gateway) registerChatSearch(mux *http.ServeMux) {
	g.regAPI(mux, "/api/search/chat", func(w http.ResponseWriter, r *http.Request) {
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit <= 0 || limit > 100 {
			limit = 20
		}
		if q == "" {
			jsonOut(w, map[string]any{"count": 0, "items": []chatSearchHit{}, "hint": "اكتب كلمة البحث في q"})
			return
		}
		docs, sessions := g.chatSearchDocs()
		hits := chatSearch(docs, q, limit)
		if hits == nil {
			hits = []chatSearchHit{}
		}
		res := map[string]any{"count": len(hits), "items": hits, "sessions": sessions, "messages": len(docs),
			"method": "tf-idf محلي على رسايل المحادثات المحفوظة. مفيش embeddings ومفيش أي اتصال شبكة."}
		if len(hits) == 0 {
			res["hint"] = "مفيش رسالة فيها الكلمة دي. جرّب كلمة أقصر."
		}
		jsonOut(w, res)
	})
	g.regAPI(mux, "/api/search/status", func(w http.ResponseWriter, r *http.Request) {
		docs, sessions := g.chatSearchDocs()
		res := map[string]any{"sessions": sessions, "messages": len(docs), "project_search": "semsearch.go (tf-idf على ملفات المشروع)",
			"chat_search": "chatsearch.go (tf-idf على المحادثات)"}
		if sessions == 0 {
			res["hint"] = "لسه مفيش محادثات محفوظة، فالفهرس فاضي."
		}
		jsonOut(w, res)
	})
}
