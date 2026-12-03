package app

// D10: token cost estimate per request from the gateway logs.
// The logs record only model, status and timing, NOT token counts. So the numbers
// here are an ASSUMPTION (average tokens per request x a reference price) and are
// labelled as an estimate. Free providers are not billed: this is "what the same
// traffic would cost at the reference price", not a real bill.

import (
	"net/http"
	"sort"
	"strconv"
)

type sdCostParams struct {
	AvgIn, AvgOut     int     // assumed tokens per request
	PriceIn, PriceOut float64 // reference USD per 1M tokens
	Days              int
}

type sdCostRow struct {
	Model    string  `json:"model"`
	Requests int     `json:"requests"`
	Tokens   int     `json:"est_tokens"`
	USD      float64 `json:"est_usd"`
}

func sdCostEstimate(rows []logEntry, p sdCostParams) (perModel []sdCostRow, total sdCostRow) {
	agg := map[string]*sdCostRow{}
	per := float64(p.AvgIn)*p.PriceIn/1e6 + float64(p.AvgOut)*p.PriceOut/1e6
	for _, e := range rows {
		if e.Result != "ok" || len(e.Attempts) == 0 {
			continue
		}
		last := e.Attempts[len(e.Attempts)-1]
		k := last.Provider + "|" + last.Model
		r := agg[k]
		if r == nil {
			r = &sdCostRow{Model: k}
			agg[k] = r
		}
		r.Requests++
		r.Tokens += p.AvgIn + p.AvgOut
		r.USD += per
		total.Requests++
		total.Tokens += p.AvgIn + p.AvgOut
		total.USD += per
	}
	for _, r := range agg {
		perModel = append(perModel, *r)
	}
	sort.Slice(perModel, func(i, j int) bool { return perModel[i].Requests > perModel[j].Requests })
	total.Model = "الإجمالي"
	return
}

func sdQInt(r *http.Request, k string, def, lo, hi int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(k))
	if err != nil || n < lo || n > hi {
		return def
	}
	return n
}

func sdQFloat(r *http.Request, k string, def float64) float64 {
	f, err := strconv.ParseFloat(r.URL.Query().Get(k), 64)
	if err != nil || f < 0 {
		return def
	}
	return f
}

func (g *Gateway) registerCostEstimate(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/cost-estimate", func(w http.ResponseWriter, r *http.Request) {
		p := sdCostParams{
			AvgIn: sdQInt(r, "avg_in", 800, 1, 1000000), AvgOut: sdQInt(r, "avg_out", 400, 1, 1000000),
			PriceIn: sdQFloat(r, "price_in", 0.5), PriceOut: sdQFloat(r, "price_out", 1.5),
			Days: sdQInt(r, "days", 1, 1, 7),
		}
		rows := g.sdLogRows(p.Days)
		if len(rows) == 0 {
			sdHint(w, "مفيش طلبات في اللوجات للفترة دي لسه.", map[string]any{"models": []sdCostRow{}})
			return
		}
		per, total := sdCostEstimate(rows, p)
		jsonOut(w, map[string]any{"ok": true, "estimate": true, "assumptions": p, "total": total, "models": per,
			"note": "تقدير تقريبي: اللوجات مش بتسجل عدد الـ tokens، فالرقم مبني على متوسط افتراضي وسعر مرجعي. مش فاتورة فعلية."})
	})
}
