package app

// D29: a free-text note per plan item, kept in data/item-notes/<project>.json
// (the plan itself is never touched).

import (
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
)

func (g *Gateway) sdNotesPath(project string) string {
	return filepath.Join(g.P.Data(), "item-notes", project+".json")
}

func (g *Gateway) sdNotesLoad(project string) map[string]string {
	m := map[string]string{}
	readJSON(g.sdNotesPath(project), &m)
	return m
}

func (g *Gateway) registerItemNotes(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/item-notes", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("project")
		if p == "" {
			sdHint(w, "اختار مشروع الأول (project=)", nil)
			return
		}
		if !projectNameRe.MatchString(p) {
			writeErr(w, 400, "اسم المشروع مش سليم")
			return
		}
		m := g.sdNotesLoad(p)
		if len(m) == 0 {
			sdHint(w, "مفيش ملاحظات على النقط لسه.", map[string]any{"notes": map[string]string{}})
			return
		}
		jsonOut(w, map[string]any{"ok": true, "count": len(m), "notes": m})
	})
	g.regAPI(mux, "/api/d/item-notes/save", func(w http.ResponseWriter, r *http.Request) {
		if !sdPost(w, r) {
			return
		}
		var in struct {
			Project string
			Item    int
			Note    string
		}
		if sdDecode(r, &in) != nil || !projectNameRe.MatchString(in.Project) || in.Item < 1 {
			writeErr(w, 400, "محتاج project ورقم نقطة")
			return
		}
		m := g.sdNotesLoad(in.Project)
		k := strconv.Itoa(in.Item)
		note := strings.TrimSpace(in.Note)
		if note == "" {
			delete(m, k)
		} else {
			m[k] = sdClip(note, 4000)
		}
		if writeJSON(g.sdNotesPath(in.Project), m) != nil {
			writeErr(w, 500, "مقدرتش أحفظ الملاحظة")
			return
		}
		jsonOut(w, map[string]any{"ok": true, "removed": note == "", "count": len(m)})
	})
}
