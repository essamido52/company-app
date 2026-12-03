package app

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// Shared helpers for stream F (kept in my own files, no shared file touched).

func fmtInt(n int) string { return strconv.Itoa(n) }

func (g *Gateway) fNow() time.Time {
	if g != nil && g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

var fOptMu sync.Mutex

func (g *Gateway) fOptPath() string { return filepath.Join(g.P.Data(), "optin-F.json") }

// fOptin reads an explicit opt-in flag. Missing file or key = false (off by default).
func (g *Gateway) fOptin(key string) bool {
	fOptMu.Lock()
	defer fOptMu.Unlock()
	m := map[string]bool{}
	if b, err := os.ReadFile(g.fOptPath()); err == nil {
		json.Unmarshal(b, &m)
	}
	return m[key]
}

func (g *Gateway) fSetOptin(key string, on bool) error {
	fOptMu.Lock()
	defer fOptMu.Unlock()
	m := map[string]bool{}
	if b, err := os.ReadFile(g.fOptPath()); err == nil {
		json.Unmarshal(b, &m)
	}
	m[key] = on
	if err := os.MkdirAll(g.P.Data(), 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	return os.WriteFile(g.fOptPath(), b, 0o644)
}

// registerF wires every stream F endpoint. The integrator adds one line for it
// (or the eight individual register functions) in extras.go.
func (g *Gateway) registerF(mux *http.ServeMux) {
	g.registerPatterns(mux)
	g.registerSecretscan(mux)
	g.registerStructural(mux)
	g.registerDepsaudit(mux)
	g.registerGolintGate(mux)
	g.registerReplay(mux)
	g.registerTeamroles(mux)
	g.registerDocslookup(mux)
	mux.HandleFunc("/api/f/optin", func(w http.ResponseWriter, r *http.Request) {
		feats := []string{"depsaudit", "docslookup"}
		if r.Method == "POST" {
			f, on := r.FormValue("feature"), r.FormValue("enabled") != "0" && r.FormValue("enabled") != "false"
			if f != "depsaudit" && f != "docslookup" {
				jsonOut(w, map[string]any{"ok": false, "hint": "الميزات اللي بتتفعل: depsaudit و docslookup."})
				return
			}
			if err := g.fSetOptin(f, on); err != nil {
				jsonOut(w, map[string]any{"ok": false, "hint": "مقدرناش نحفظ الإعداد: " + err.Error()})
				return
			}
		}
		st := map[string]bool{}
		for _, f := range feats {
			st[f] = g.fOptin(f)
		}
		jsonOut(w, map[string]any{"ok": true, "optin": st, "summary": "الميزات دي مقفولة افتراضيًا ومش بتكلم النت غير لما تفعلها."})
	})
}
