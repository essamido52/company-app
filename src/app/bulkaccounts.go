package app

// A18 (group 2 #27): enable/disable accounts in bulk. One request, one save,
// the same rules as the single toggle.

import (
	"net/http"
)

func (g *Gateway) registerBulkToggle(mux *http.ServeMux) {
	g.regAPI(mux, "/api/accounts/toggle-bulk", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			IDs     []string `json:"ids"`
			Enabled bool     `json:"enabled"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		if len(in.IDs) == 0 {
			writeErr(w, 400, "اختار حساب واحد على الأقل")
			return
		}
		want := map[string]bool{}
		for _, id := range in.IDs {
			want[id] = true
		}
		g.mu.Lock()
		changed, missing := 0, 0
		for i := range g.Accounts {
			if want[g.Accounts[i].ID] {
				delete(want, g.Accounts[i].ID)
				if g.Accounts[i].Enabled != in.Enabled {
					g.Accounts[i].Enabled = in.Enabled
					changed++
				}
			}
		}
		missing = len(want)
		err := g.saveAccounts()
		g.mu.Unlock()
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		verb := "اتفعّل"
		if !in.Enabled {
			verb = "اتوقف"
		}
		jsonOut(w, map[string]any{"ok": true, "changed": changed, "missing": missing, "message": verb + " " + itoa(changed) + " حساب"})
	})
}
