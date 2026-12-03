package app

import (
	"testing"
	"time"
)

func TestStreamD_RetryPolicy(t *testing.T) {
	g := sdTestGW(t)
	g.Providers = []Provider{{ID: "p", CooldownSec: 90}}
	m := sdMux(g)
	_, o := sdDo(t, m, "GET", "/api/d/retry-policy", nil)
	if o["engine_max_tries"] != float64(5) || o["backoff_max_hours"] != float64(6) || o["providers"].([]any)[0].(map[string]any)["cooldown_sec"] != float64(90) {
		t.Fatalf("%v", o)
	}
	g.Eng = &Engine{MaxTry: 7, Retry: 30 * time.Second}
	_, o = sdDo(t, m, "GET", "/api/d/retry-policy", nil)
	if o["engine_max_tries"] != float64(7) || o["engine_wait_sec"] != float64(30) {
		t.Fatal("reads live engine values")
	}
	// the documented 6h cap and doubling must match the router
	p := Provider{ID: "p", LimitScope: "account"}
	a := Account{ID: "a"}
	for i := 0; i < 10; i++ {
		g.setCooldown(p, a, "m", time.Hour, false)
	}
	if left := g.cool["acct:a"].Sub(g.now()); left > 6*time.Hour+time.Minute {
		t.Fatalf("cap broken: %v", left)
	}
}
