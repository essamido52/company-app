package app

// A18 (group 2 #30): remember the last project the owner worked on, on the
// machine (not only in the browser's localStorage), so a fresh browser or a
// cleared profile still opens it.

import (
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func (g *Gateway) registerLastProject(mux *http.ServeMux) {
	path := filepath.Join(g.P.Data(), "lastproject.json")
	g.regAPI(mux, "/api/lastproject", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			var in struct {
				Project string `json:"project"`
			}
			if !readJSONBody(w, r, &in) {
				return
			}
			if !projectNameRe.MatchString(in.Project) {
				writeErr(w, 400, "اسم المشروع غير سليم")
				return
			}
			if st, err := os.Stat(g.projectPath(in.Project)); err != nil || !st.IsDir() {
				writeErr(w, 404, "مفيش مشروع بالاسم ده")
				return
			}
			if writeJSON(path, map[string]string{"project": in.Project, "at": time.Now().Format(time.RFC3339)}) != nil {
				writeErr(w, 500, "مقدرتش أحفظ")
				return
			}
			jsonOut(w, map[string]any{"ok": true})
			return
		}
		var lp struct {
			Project string `json:"project"`
			At      string `json:"at"`
		}
		readJSON(path, &lp)
		jsonOut(w, map[string]any{"ok": true, "project": lp.Project, "at": lp.At})
	})
}
