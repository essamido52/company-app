package app

// D18: daily limit bars per provider. Usage comes from today's request logs.
// Limits are set by the user (the app has no verified daily limit per provider).

import (
	"net/http"
	"path/filepath"
	"sort"
)

type sdBar struct {
	Provider string  `json:"provider"`
	Used     int     `json:"used"`
	Limit    int     `json:"limit"` // 0 = not set
	Percent  float64 `json:"percent"`
	Level    string  `json:"level"` // none | ok | warn | full
}

func sdBars(rows []logEntry, limits map[string]int) []sdBar {
	used := map[string]int{}
	for _, e := range rows {
		if e.Result == "ok" && len(e.Attempts) > 0 {
			used[e.Attempts[len(e.Attempts)-1].Provider]++
		}
	}
	for p := range limits {
		if _, ok := used[p]; !ok {
			used[p] = 0
		}
	}
	var out []sdBar
	for p, n := range used {
		b := sdBar{Provider: p, Used: n, Limit: limits[p], Level: "none"}
		if b.Limit > 0 {
			b.Percent = float64(n) * 100 / float64(b.Limit)
			switch {
			case b.Percent >= 100:
				b.Level = "full"
			case b.Percent >= 80:
				b.Level = "warn"
			default:
				b.Level = "ok"
			}
		}
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Provider < out[j].Provider })
	return out
}

func (g *Gateway) sdLimitsPath() string { return filepath.Join(g.P.Data(), "daily-limits.json") }

func (g *Gateway) registerLimitBars(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/limit-bars", func(w http.ResponseWriter, r *http.Request) {
		g.refreshTiers(tierFreshFor)
		limits, sug := g.effectiveLimits()
		own := map[string]int{}
		readJSON(g.sdLimitsPath(), &own)
		bars := sdBars(g.sdLogRows(1), limits)
		if len(bars) == 0 {
			sdHint(w, "مفيش طلبات النهاردة لسه.", map[string]any{"bars": []sdBar{}, "suggested": sug, "own": own})
			return
		}
		jsonOut(w, map[string]any{"ok": true, "bars": bars, "suggested": sug, "own": own, "note": "الحد اليومي بتحدده إنت لكل مزود، ولو مزود (OpenRouter المجاني) بلّغ بحده بنقترحه تلقائيًا وتقدر تغيّره. من غير حد الشريط بيعرض العدد بس."})
	})
	g.regAPI(mux, "/api/d/limit-bars/set", func(w http.ResponseWriter, r *http.Request) {
		if !sdPost(w, r) {
			return
		}
		var in struct {
			Provider string
			Limit    int
		}
		if sdDecode(r, &in) != nil || in.Limit < 0 {
			writeErr(w, 400, "محتاج provider وحد رقم موجب (0 يشيل الحد)")
			return
		}
		if _, ok := g.provByID(in.Provider); !ok {
			writeErr(w, 404, "المزود ده مش معروف")
			return
		}
		limits := map[string]int{}
		readJSON(g.sdLimitsPath(), &limits)
		if in.Limit == 0 {
			delete(limits, in.Provider)
		} else {
			limits[in.Provider] = in.Limit
		}
		if writeJSON(g.sdLimitsPath(), limits) != nil {
			writeErr(w, 500, "مقدرتش أحفظ")
			return
		}
		jsonOut(w, map[string]any{"ok": true, "limits": limits})
	})
}
