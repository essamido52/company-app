package app

import (
	"testing"
	"time"
)

func TestStreamD_ResetCalendar(t *testing.T) {
	g := sdTestGW(t)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	g.Now = func() time.Time { return now }
	g.Accounts = []Account{{ID: "a1", Provider: "groq", Label: "Main"}}
	g.cool["acct:a1"] = now.Add(10 * time.Minute)
	g.cool["model:a1|m"] = now.Add(5 * time.Minute)
	g.cool["acct:a1|old"] = now.Add(-time.Minute)
	rs := g.sdResets()
	if len(rs) != 2 || rs[0].Model != "m" || rs[0].InSec != 300 || rs[1].Provider != "groq" || rs[1].Account != "Main" {
		t.Fatalf("%+v", rs)
	}
	m := sdMux(g)
	if _, o := sdDo(t, m, "GET", "/api/d/reset-calendar", nil); o["count"] != float64(2) {
		t.Fatalf("%v", o)
	}
	g.cool = map[string]time.Time{}
	if _, o := sdDo(t, m, "GET", "/api/d/reset-calendar", nil); o["empty"] != true {
		t.Fatal("hint")
	}
}
