package app

import (
	"context"
	"testing"
)

func TestStreamD_Playground(t *testing.T) {
	f := &sdFake{}
	for _, bad := range []string{"", "auto", "AUTO-light"} {
		if _, err := sdPlay(context.Background(), f.llm, bad, "", "hi"); err == nil {
			t.Fatalf("model %q must be refused", bad)
		}
	}
	if _, err := sdPlay(context.Background(), f.llm, "p|m", "", "  "); err == nil {
		t.Fatal("empty prompt must be refused")
	}
	if len(f.calls) != 0 {
		t.Fatal("no model call expected for refused input")
	}
	r, err := sdPlay(context.Background(), f.llm, "p|m", "sys", "hello")
	if err != nil || r.Requested != "p|m" || r.Model != "p|m-used" || len(f.calls) != 1 || f.calls[0] != "p|m" {
		t.Fatalf("%+v %v %v", r, err, f.calls)
	}
}

func TestStreamD_PlaygroundHTTP(t *testing.T) {
	g := sdTestGW(t)
	m := sdMux(g)
	if c, _ := sdDo(t, m, "GET", "/api/d/playground", nil); c != 405 {
		t.Fatalf("GET should be 405, got %d", c)
	}
	c, out := sdDo(t, m, "GET", "/api/d/playground/models", nil)
	if c != 200 || out["empty"] != true || out["hint"] == nil {
		t.Fatalf("%d %v", c, out)
	}
	if c, _ := sdDo(t, m, "POST", "/api/d/playground", map[string]string{"model": "auto", "prompt": "x"}); c != 400 {
		t.Fatalf("auto must be 400, got %d", c)
	}
}

func TestStreamD_PlaygroundModels(t *testing.T) {
	g := sdTestGW(t)
	g.Providers = []Provider{{ID: "p1", Enabled: true, RotateAccounts: true}, {ID: "p2", Enabled: true}}
	g.Accounts = []Account{{ID: "a1", Provider: "p1", Enabled: true}}
	g.Models["p1"] = []string{"m1", "m2"}
	g.Models["p2"] = []string{"x"}
	ms := g.sdPlayModels()
	if len(ms) != 2 || ms[0].Value != "p1|m1" {
		t.Fatalf("%+v", ms)
	}
}
