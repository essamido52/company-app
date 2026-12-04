package app

// A18 (group 2 #11 and #12): tags, a colour and a note on each account. The
// metadata lives in data/accountmeta.json keyed by the account ID; the key
// itself is never touched. A note/tag for an account that was removed stays
// on disk (nothing user-owned is deleted) but is only shown with its account.

import (
	"net/http"
	"strings"
)

type accountMeta struct {
	Tags  []string `json:"tags,omitempty"`
	Color string   `json:"color,omitempty"`
	Note  string   `json:"note,omitempty"`
}

// accountColors are the colour names the UI offers, with their hex.
var accountColors = map[string]string{
	"أخضر": "#4ade80", "أصفر": "#fbbf24", "أحمر": "#f87171",
	"أزرق": "#60a5fa", "بنفسجي": "#c084fc", "وردي": "#f472b6",
}

func (g *Gateway) accountMetaFile() string { return scDataFile(g, "accountmeta.json") }

func (g *Gateway) accountMetaLoad() map[string]accountMeta {
	out := map[string]accountMeta{}
	_ = readJSON(g.accountMetaFile(), &out)
	return out
}

// cleanMeta normalizes tags, colour and note. A colour is a known name or a
// #hex value; anything else is dropped.
func cleanMeta(in accountMeta) accountMeta {
	var tags []string
	seen := map[string]bool{}
	for _, t := range in.Tags {
		t = strings.TrimSpace(t)
		if t == "" || len(t) > 40 || seen[t] {
			continue
		}
		seen[t] = true
		tags = append(tags, t)
		if len(tags) >= 10 {
			break
		}
	}
	in.Tags = tags
	c := strings.TrimSpace(in.Color)
	if hex, ok := accountColors[c]; ok {
		c = hex
	}
	if c != "" {
		ok := strings.HasPrefix(c, "#") && (len(c) == 4 || len(c) == 7)
		if ok {
			for _, r := range c[1:] {
				if !('0' <= r && r <= '9' || 'a' <= r && r <= 'f' || 'A' <= r && r <= 'F') {
					ok = false
				}
			}
		}
		if !ok {
			c = ""
		}
	}
	in.Color = c
	in.Note = strings.TrimSpace(in.Note)
	if len(in.Note) > 500 {
		in.Note = in.Note[:500]
	}
	return in
}

func (g *Gateway) registerAccountMeta(mux *http.ServeMux) {
	g.regAPI(mux, "/api/accounts/meta", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]any{"ok": true, "meta": g.accountMetaLoad(), "colors": accountColors})
	})
	g.regAPI(mux, "/api/accounts/meta/set", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID    string   `json:"id"`
			Tags  []string `json:"tags"`
			Color string   `json:"color"`
			Note  string   `json:"note"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		g.mu.Lock()
		known := false
		for _, a := range g.Accounts {
			known = known || a.ID == in.ID
		}
		g.mu.Unlock()
		if !known {
			writeErr(w, 404, "مفيش حساب بالرقم ده")
			return
		}
		all := g.accountMetaLoad()
		m := cleanMeta(accountMeta{Tags: in.Tags, Color: in.Color, Note: in.Note})
		if len(m.Tags) == 0 && m.Color == "" && m.Note == "" {
			delete(all, in.ID) // an emptied entry is just absent
		} else {
			all[in.ID] = m
		}
		if writeJSON(g.accountMetaFile(), all) != nil {
			writeErr(w, 500, "مقدرتش أحفظ")
			return
		}
		jsonOut(w, map[string]any{"ok": true, "meta": all[in.ID]})
	})
}
