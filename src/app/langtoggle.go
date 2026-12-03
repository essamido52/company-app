package app

// D24: language toggle (ar/en) for the fixed UI strings.

import (
	"net/http"
	"path/filepath"
)

var sdStrings = map[string]map[string]string{
	"ar": {"send": "ابعت", "stop": "وقّف", "settings": "الإعدادات", "new_chat": "محادثة جديدة", "empty": "لسه مفيش حاجة هنا", "saved": "اتحفظ"},
	"en": {"send": "Send", "stop": "Stop", "settings": "Settings", "new_chat": "New chat", "empty": "Nothing here yet", "saved": "Saved"},
}

func sdLangOK(l string) bool { _, ok := sdStrings[l]; return ok }

func (g *Gateway) registerLangToggle(mux *http.ServeMux) {
	path := filepath.Join(g.P.Data(), "lang.json")
	cur := func() string {
		var c struct{ Lang string }
		readJSON(path, &c)
		if !sdLangOK(c.Lang) {
			return "ar"
		}
		return c.Lang
	}
	g.regAPI(mux, "/api/d/lang", func(w http.ResponseWriter, r *http.Request) {
		l := cur()
		if q := r.URL.Query().Get("lang"); sdLangOK(q) {
			l = q
		}
		jsonOut(w, map[string]any{"ok": true, "lang": l, "dir": map[string]string{"ar": "rtl", "en": "ltr"}[l], "strings": sdStrings[l]})
	})
	g.regAPI(mux, "/api/d/lang/set", func(w http.ResponseWriter, r *http.Request) {
		if !sdPost(w, r) {
			return
		}
		var in struct{ Lang string }
		if sdDecode(r, &in) != nil || !sdLangOK(in.Lang) {
			writeErr(w, 400, "اللغة لازم تبقى ar أو en")
			return
		}
		if writeJSON(path, map[string]string{"Lang": in.Lang}) != nil {
			writeErr(w, 500, "مقدرتش أحفظ")
			return
		}
		jsonOut(w, map[string]any{"ok": true, "lang": in.Lang})
	})
}
