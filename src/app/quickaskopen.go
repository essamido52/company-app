package app

// 173: a global shortcut needs one thing the operating system can call: an entry point
// that opens the quick-ask box from outside the page. The native window's hotkey, the tray
// and any local tool post here; the page picks the request up on its next look and opens
// the box. The key binding stays a thin adapter over this one path, so "open quick ask
// from anywhere" is a behaviour this tree can test instead of a claim about a hotkey.

import (
	"net/http"
	"sync/atomic"
)

var quickAskPending atomic.Bool

func (g *Gateway) registerQuickAskOpen(mux *http.ServeMux) {
	g.regAPI(mux, "/api/quickask/open", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, 405, "POST only")
			return
		}
		quickAskPending.Store(true)
		jsonOut(w, map[string]any{"ok": true, "note": "الصفحة هتفتح صندوق السؤال السريع في أول نظرة"})
	})
	g.regAPI(mux, "/api/quickask/pending", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]any{"ok": true, "open": quickAskPending.Swap(false)})
	})
}
