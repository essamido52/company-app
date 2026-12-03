package app

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func h3Mux(g *Gateway) *http.ServeMux {
	m := http.NewServeMux()
	g.registerEventTrigger(m)
	g.registerRecipes(m)
	g.registerPromptLib(m)
	return m
}

func h3JSON(v any) []byte { b, _ := json.Marshal(v); return b }

func TestH3Recipes(t *testing.T) {
	g := sdTestGW(t)
	m := h3Mux(g)
	var engCalls []string
	oe, oc := rcRunEngine, rcRunCommand
	rcRunEngine = func(g *Gateway, p string) (string, error) { engCalls = append(engCalls, p); return "engine ok", nil }
	rcRunCommand = func(g *Gateway, p, n string, a []string) (string, error) { return "", http.ErrNotSupported }
	defer func() { rcRunEngine, rcRunCommand = oe, oc }()

	if c, o := sdDo(t, m, "GET", "/api/recipes", nil); c != 200 || o["empty"] != true {
		t.Fatal("empty hint")
	}
	c, o := sdDo(t, m, "POST", "/api/recipes", map[string]any{"name": "bad name!", "steps": []any{map[string]any{"kind": "zzz"}}})
	if c != 400 || o["problems"] == nil || len(o["problems"].([]any)) != 2 {
		t.Fatalf("validation %d %v", c, o)
	}
	sdDo(t, m, "POST", "/api/d/prompts/save", map[string]string{"id": "p1", "text": "قارن {{a}}"})
	rec := map[string]any{"name": "r1", "steps": []any{
		map[string]any{"kind": "prompt", "params": map[string]string{"id": "p1", "var_a": "Go"}},
		map[string]any{"kind": "engine", "params": map[string]string{"project": "demo"}},
	}}
	if c, _ := sdDo(t, m, "POST", "/api/recipes", rec); c != 200 {
		t.Fatal("save")
	}
	c, o = sdDo(t, m, "POST", "/api/recipes/run", map[string]string{"name": "r1"})
	rs := o["results"].([]any)
	if c != 200 || o["ok"] != true || len(rs) != 2 || rs[0].(map[string]any)["note"] != "قارن Go" || len(engCalls) != 1 {
		t.Fatalf("run %v", o)
	}
	// missing prompt var stops the run before the engine step
	rec["name"] = "r2"
	rec["steps"].([]any)[0] = map[string]any{"kind": "prompt", "params": map[string]string{"id": "p1"}}
	sdDo(t, m, "POST", "/api/recipes", rec)
	_, o = sdDo(t, m, "POST", "/api/recipes/run", map[string]string{"name": "r2"})
	if o["ok"] != false || o["stopped_early"] != true || len(engCalls) != 1 || !strings.Contains(string(h3JSON(o)), "var_") {
		t.Fatalf("stop %v", o)
	}
	if c, _ := sdDo(t, m, "POST", "/api/recipes/run", map[string]string{"name": "nope"}); c != 404 {
		t.Fatal("404")
	}
}
