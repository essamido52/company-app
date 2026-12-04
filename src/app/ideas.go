package app

// A18 (group 1 #19, group 5 #10 in the build order): a quick idea box, global
// (not per project). One text field, one list, delete your own entries. Saved
// in data/ideas.json; nothing is sent anywhere.

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

type scIdea struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	At   string `json:"at"`
}

func (g *Gateway) scIdeasFile() string { return scDataFile(g, "ideas.json") }

func (g *Gateway) scLoadIdeas() []scIdea {
	var out []scIdea
	_ = readJSON(g.scIdeasFile(), &out)
	return out
}

func (g *Gateway) registerIdeas(mux *http.ServeMux) {
	g.regAPI(mux, "/api/ideas", func(w http.ResponseWriter, r *http.Request) {
		ideas := g.scLoadIdeas()
		if ideas == nil {
			ideas = []scIdea{}
		}
		jsonOut(w, map[string]any{"ok": true, "ideas": ideas})
	})
	g.regAPI(mux, "/api/ideas/add", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Text string `json:"text"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		text := strings.TrimSpace(in.Text)
		if text == "" {
			writeErr(w, 400, "اكتب الفكرة الأول")
			return
		}
		if len(text) > 1000 {
			text = text[:1000]
		}
		ideas := g.scLoadIdeas()
		ideas = append([]scIdea{{ID: strconv.FormatInt(time.Now().UnixNano(), 10), Text: text, At: time.Now().Format("2006-01-02 15:04")}}, ideas...)
		if len(ideas) > 200 {
			ideas = ideas[:200]
		}
		if err := writeJSON(g.scIdeasFile(), ideas); err != nil {
			writeErr(w, 500, "مقدرتش أحفظ")
			return
		}
		jsonOut(w, map[string]any{"ok": true, "ideas": ideas})
	})
	g.regAPI(mux, "/api/ideas/delete", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID string `json:"id"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		want := in.ID
		ideas := g.scLoadIdeas()
		out := ideas[:0]
		for _, i := range ideas {
			if i.ID != want {
				out = append(out, i)
			}
		}
		if err := writeJSON(g.scIdeasFile(), out); err != nil {
			writeErr(w, 500, "مقدرتش أحفظ")
			return
		}
		jsonOut(w, map[string]any{"ok": true, "ideas": out})
	})
}
