package app

import "testing"

func TestStreamD_LimitBars(t *testing.T) {
	ok := func(p string) logEntry { return logEntry{Result: "ok", Attempts: []attemptLog{{Provider: p}}} }
	rows := []logEntry{ok("a"), ok("a"), ok("a"), ok("a"), ok("b"), {Result: "paused", Attempts: []attemptLog{{Provider: "b"}}}}
	bars := sdBars(rows, map[string]int{"a": 5, "b": 1, "c": 10})
	by := map[string]sdBar{}
	for _, b := range bars {
		by[b.Provider] = b
	}
	if by["a"].Level != "warn" || by["a"].Percent != 80 || by["b"].Level != "full" || by["c"].Used != 0 || by["c"].Level != "ok" {
		t.Fatalf("%+v", bars)
	}
	if sdBars(rows[:1], nil)[0].Level != "none" {
		t.Fatal("no limit set shows count only")
	}
	g := sdTestGW(t)
	g.Providers = []Provider{{ID: "a"}}
	m := sdMux(g)
	if c, _ := sdDo(t, m, "POST", "/api/d/limit-bars/set", map[string]any{"provider": "zz", "limit": 5}); c != 404 {
		t.Fatal("unknown provider")
	}
	if c, _ := sdDo(t, m, "POST", "/api/d/limit-bars/set", map[string]any{"provider": "a", "limit": -1}); c != 400 {
		t.Fatal("negative")
	}
	sdDo(t, m, "POST", "/api/d/limit-bars/set", map[string]any{"provider": "a", "limit": 3})
	g.logRequest("auto", []attemptLog{{Provider: "a", Status: 200}}, 0, "ok")
	_, o := sdDo(t, m, "GET", "/api/d/limit-bars", nil)
	b := o["bars"].([]any)[0].(map[string]any)
	if b["limit"] != float64(3) || b["used"] != float64(1) {
		t.Fatalf("%v", o)
	}
}
