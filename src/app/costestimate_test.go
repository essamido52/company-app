package app

import (
	"math"
	"testing"
)

func TestStreamD_CostEstimate(t *testing.T) {
	rows := []logEntry{
		{Result: "ok", Attempts: []attemptLog{{Provider: "p", Model: "m1", Status: 429}, {Provider: "q", Model: "m2", Status: 200}}},
		{Result: "ok", Attempts: []attemptLog{{Provider: "q", Model: "m2", Status: 200}}},
		{Result: "paused", Attempts: []attemptLog{{Provider: "q", Model: "m2"}}},
		{Result: "ok"},
	}
	per, tot := sdCostEstimate(rows, sdCostParams{AvgIn: 1000, AvgOut: 1000, PriceIn: 1, PriceOut: 3})
	if tot.Requests != 2 || tot.Tokens != 4000 || len(per) != 1 || per[0].Model != "q|m2" {
		t.Fatalf("%+v %+v", per, tot)
	}
	if math.Abs(tot.USD-0.008) > 1e-9 {
		t.Fatalf("usd=%v", tot.USD)
	}
}

func TestStreamD_CostEstimateHTTP(t *testing.T) {
	g := sdTestGW(t)
	m := sdMux(g)
	if _, o := sdDo(t, m, "GET", "/api/d/cost-estimate", nil); o["empty"] != true {
		t.Fatal("empty hint")
	}
	g.logRequest("auto", []attemptLog{{Provider: "p", Model: "m", Status: 200}}, 0, "ok")
	_, o := sdDo(t, m, "GET", "/api/d/cost-estimate?avg_in=100&avg_out=100", nil)
	if o["estimate"] != true || o["note"] == nil || o["total"].(map[string]any)["requests"] != float64(1) {
		t.Fatalf("%v", o)
	}
}
