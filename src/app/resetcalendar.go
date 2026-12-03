package app

// D11: provider reset calendar built from the live cooldown map.

import (
	"net/http"
	"sort"
	"strings"
	"time"
)

type sdReset struct {
	Provider string `json:"provider"`
	Account  string `json:"account"`
	Model    string `json:"model,omitempty"`
	Until    string `json:"until"`
	InSec    int    `json:"in_seconds"`
}

func (g *Gateway) sdResets() []sdReset {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	accs := map[string]Account{}
	for _, a := range g.Accounts {
		accs[a.ID] = a
	}
	var out []sdReset
	for k, t := range g.cool {
		if !t.After(now) {
			continue
		}
		key := strings.TrimPrefix(strings.TrimPrefix(k, "acct:"), "model:")
		id, model := key, ""
		if i := strings.Index(key, "|"); i >= 0 {
			id, model = key[:i], key[i+1:]
		}
		a, ok := accs[id]
		prov, label := "غير معروف", id
		if ok {
			prov, label = a.Provider, a.Label
		}
		out = append(out, sdReset{prov, label, model, t.Format(time.RFC3339), int(t.Sub(now).Seconds())})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].InSec < out[j].InSec })
	return out
}

func (g *Gateway) registerResetCalendar(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/reset-calendar", func(w http.ResponseWriter, r *http.Request) {
		rs := g.sdResets()
		if len(rs) == 0 {
			sdHint(w, "مفيش مزود في cooldown دلوقتي. كله متاح.", map[string]any{"resets": []sdReset{}})
			return
		}
		jsonOut(w, map[string]any{"ok": true, "count": len(rs), "next": rs[0], "resets": rs})
	})
}
