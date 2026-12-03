package app

// D15: run artifacts view: which files each plan item produced, read from the
// engine's "write" events.

import (
	"net/http"
	"sort"
	"strings"
)

type sdArtifact struct {
	Item  int      `json:"item"`
	Files []string `json:"files"`
}

// sdArtifactsFrom folds "كتب: a, b" write events into files per plan item.
func sdArtifactsFrom(evs []Event) []sdArtifact {
	by := map[int]map[string]bool{}
	for _, e := range evs {
		if e.Kind != "write" || !strings.HasPrefix(e.Text, "كتب:") {
			continue
		}
		if by[e.Item] == nil {
			by[e.Item] = map[string]bool{}
		}
		for _, f := range strings.Split(strings.TrimPrefix(e.Text, "كتب:"), ",") {
			if f = strings.TrimSpace(f); f != "" {
				by[e.Item][f] = true
			}
		}
	}
	var out []sdArtifact
	for it, fs := range by {
		a := sdArtifact{Item: it, Files: sdSortedKeys(fs)}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Item < out[j].Item })
	return out
}

func (g *Gateway) registerArtifacts(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/artifacts", func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("project")
		if name == "" {
			sdHint(w, "اختار مشروع الأول (project=)", nil)
			return
		}
		if !projectNameRe.MatchString(name) {
			writeErr(w, 400, "اسم المشروع مش سليم")
			return
		}
		if g.Mem == nil {
			sdHint(w, "الذاكرة لسه مش شغالة.", nil)
			return
		}
		rows, err := g.Mem.DB.Query(`SELECT id,ts,kind,role,model,item,text FROM events WHERE project=? AND kind='write' ORDER BY id`, name)
		if err != nil {
			writeErr(w, 500, "مقدرتش أقرا السجل")
			return
		}
		defer rows.Close()
		var evs []Event
		for rows.Next() {
			var e Event
			var kind, role, model, text *string
			var item *int
			if rows.Scan(&e.ID, &e.TS, &kind, &role, &model, &item, &text) != nil {
				continue
			}
			if kind != nil {
				e.Kind = *kind
			}
			if item != nil {
				e.Item = *item
			}
			if text != nil {
				e.Text = *text
			}
			evs = append(evs, e)
		}
		arts := sdArtifactsFrom(evs)
		if len(arts) == 0 {
			sdHint(w, "لسه مفيش ملفات ناتجة من تشغيل المشروع ده.", map[string]any{"items": []sdArtifact{}})
			return
		}
		jsonOut(w, map[string]any{"ok": true, "count": len(arts), "items": arts})
	})
}
