package app

// D21: sound on done/error. A flag only: the UI decides how to play it.

import (
	"net/http"
	"path/filepath"
)

type sdSoundCfg struct {
	OnDone  bool `json:"on_done"`
	OnError bool `json:"on_error"`
}

func (g *Gateway) registerSounds(mux *http.ServeMux) {
	path := filepath.Join(g.P.Data(), "sounds.json")
	g.regAPI(mux, "/api/d/sounds", func(w http.ResponseWriter, r *http.Request) {
		var c sdSoundCfg
		readJSON(path, &c)
		jsonOut(w, map[string]any{"ok": true, "config": c})
	})
	g.regAPI(mux, "/api/d/sounds/set", func(w http.ResponseWriter, r *http.Request) {
		if !sdPost(w, r) {
			return
		}
		var c sdSoundCfg
		readJSON(path, &c)
		var in struct {
			OnDone  *bool `json:"on_done"`
			OnError *bool `json:"on_error"`
		}
		if sdDecode(r, &in) != nil {
			writeErr(w, 400, "الطلب مش JSON سليم")
			return
		}
		if in.OnDone != nil {
			c.OnDone = *in.OnDone
		}
		if in.OnError != nil {
			c.OnError = *in.OnError
		}
		if writeJSON(path, c) != nil {
			writeErr(w, 500, "مقدرتش أحفظ")
			return
		}
		jsonOut(w, map[string]any{"ok": true, "config": c})
	})
}
