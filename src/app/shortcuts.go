package app

// D22: keyboard shortcuts map (backend description + user overrides, with conflict detection).

import (
	"net/http"
	"path/filepath"
	"strings"
)

type sdShortcut struct {
	ID   string `json:"id"`
	Keys string `json:"keys"`
	Desc string `json:"desc"`
}

var sdDefaultShortcuts = []sdShortcut{
	{"send", "Ctrl+Enter", "ابعت الرسالة"},
	{"newline", "Shift+Enter", "سطر جديد في الرسالة"},
	{"new_chat", "Ctrl+Shift+N", "محادثة جديدة"},
	{"search", "Ctrl+K", "بحث سريع"},
	{"stop", "Esc", "وقّف الرد الحالي"},
	{"settings", "Ctrl+,", "افتح الإعدادات"},
	{"quickask", "Ctrl+J", "سؤال سريع"},
}

func sdMergeShortcuts(over map[string]string) (list []sdShortcut, conflicts []string) {
	conflicts = []string{}
	used := map[string]string{}
	for _, s := range sdDefaultShortcuts {
		if k, ok := over[s.ID]; ok && strings.TrimSpace(k) != "" {
			s.Keys = k
		}
		nk := strings.ToLower(strings.ReplaceAll(s.Keys, " ", ""))
		if other, dup := used[nk]; dup {
			conflicts = append(conflicts, other+" و "+s.ID+" على نفس الاختصار "+s.Keys)
		}
		used[nk] = s.ID
		list = append(list, s)
	}
	return
}

func (g *Gateway) registerShortcuts(mux *http.ServeMux) {
	path := filepath.Join(g.P.Data(), "shortcuts.json")
	g.regAPI(mux, "/api/d/shortcuts", func(w http.ResponseWriter, r *http.Request) {
		over := map[string]string{}
		readJSON(path, &over)
		list, conf := sdMergeShortcuts(over)
		jsonOut(w, map[string]any{"ok": true, "shortcuts": list, "conflicts": conf})
	})
	g.regAPI(mux, "/api/d/shortcuts/set", func(w http.ResponseWriter, r *http.Request) {
		if !sdPost(w, r) {
			return
		}
		var in struct{ ID, Keys string }
		if sdDecode(r, &in) != nil {
			writeErr(w, 400, "الطلب مش JSON سليم")
			return
		}
		known := false
		for _, s := range sdDefaultShortcuts {
			known = known || s.ID == in.ID
		}
		if !known {
			writeErr(w, 404, "الاختصار ده مش معروف")
			return
		}
		over := map[string]string{}
		readJSON(path, &over)
		if strings.TrimSpace(in.Keys) == "" {
			delete(over, in.ID)
		} else {
			over[in.ID] = strings.TrimSpace(in.Keys)
		}
		if writeJSON(path, over) != nil {
			writeErr(w, 500, "مقدرتش أحفظ")
			return
		}
		list, conf := sdMergeShortcuts(over)
		jsonOut(w, map[string]any{"ok": true, "shortcuts": list, "conflicts": conf})
	})
}
