package app

// Rafeeq: the friends' program. Same code as Zaynox, second binary, gated:
// until a device is approved by Mo's signed code it shows only the lock screen.

import (
	"net/http"
	"strings"
)

// rafeeqGate blocks every endpoint except the lock ones until approval.
func (g *Gateway) rafeeqGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/" || strings.HasPrefix(p, "/api/lock/") || p == "/api/version" {
			next.ServeHTTP(w, r)
			return
		}
		if !g.rafeeqApproved() {
			writeErr(w, 403, "رفيق مقفول: ابعت الـ Device ID لـ Mo عشان يوافق على جهازك")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// rafeeqHandler is the small mux for the friends' build: accounts, rules,
// chat gateway and updates. Everything else stays in Zaynox.
func (g *Gateway) rafeeqHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(rafeeqHTML)
	})
	mux.HandleFunc("/v1/chat/completions", g.rafeeqChat) // 218: logs one line per request
	mux.HandleFunc("/api/rafeeq/log", g.handleRafeeqLogFriend)
	mux.HandleFunc("/v1/models", g.handleV1Models)
	mux.HandleFunc("/api/status", g.handleStatus)
	mux.HandleFunc("/api/rafeeq/catalog", g.handleRafeeqCatalog) // 220: names only, behind the gate
	mux.HandleFunc("/api/account/add", g.handleAdd)
	mux.HandleFunc("/api/account/delete", g.handleDelete)
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) { jsonOut(w, map[string]string{"version": Version}) })
	mux.HandleFunc("/api/update/check", g.handleUpdateCheck)
	mux.HandleFunc("/api/update/apply", g.handleUpdateApply)
	mux.HandleFunc("/api/update/rollback", g.handleUpdateRollback)
	mux.HandleFunc("/api/update/interval", g.handleUpdateInterval)
	mux.HandleFunc("/api/update/log", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]string{"note": "سجل التحديث في مجلد logs"})
	})
	g.registerCompany(mux) // chat + rules + accounts status (company pages removed by flavor in stage 3 UI)
	g.registerProbe(mux)   // model checking + free lists
	g.registerBench(mux)   // model ranking
	g.registerOps(mux)     // live status card
	g.registerRafeeqGate(mux)
	g.registerRafeeqOwnerAPI(mux) // Rafeeq serves its own owner registration too
	g.registerChat2(mux)
	return g.rafeeqGate(guard(mux))
}
