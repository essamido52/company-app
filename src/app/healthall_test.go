package app

import "testing"

func TestStreamD_HealthAll(t *testing.T) {
	g := sdTestGW(t)
	m := sdMux(g)
	c, o := sdDo(t, m, "GET", "/api/d/health", nil)
	if c != 200 || o["ok"] != true || o["overall"] != "hint" || o["fails"] != float64(0) {
		t.Fatalf("a fresh install is hints, not failures: %d %v", c, o)
	}
	g.Providers = []Provider{{ID: "p"}}
	g.Accounts = []Account{{ID: "a", Provider: "p", Enabled: true}}
	g.Models["p"] = []string{"m"}
	mem, err := OpenMemory(g.P.Root)
	if err != nil {
		t.Fatal(err)
	}
	defer mem.Close()
	g.Mem = mem
	_, o = sdDo(t, m, "GET", "/api/d/health", nil)
	if o["overall"] != "ok" {
		t.Fatalf("%v", o)
	}
	sdWriteFile(t, g.P.Root, "config/personas.json", "{bad")
	_, o = sdDo(t, m, "GET", "/api/d/health", nil)
	if o["overall"] != "fail" || o["ok"] != false {
		t.Fatalf("a broken personas file must show: %v", o)
	}
}
