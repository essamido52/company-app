package app

import "testing"

func TestStreamD_Sounds(t *testing.T) {
	g := sdTestGW(t)
	m := sdMux(g)
	_, o := sdDo(t, m, "GET", "/api/d/sounds", nil)
	c := o["config"].(map[string]any)
	if c["on_done"] != false || c["on_error"] != false {
		t.Fatal("default off")
	}
	sdDo(t, m, "POST", "/api/d/sounds/set", map[string]any{"on_done": true})
	_, o = sdDo(t, m, "GET", "/api/d/sounds", nil)
	c = o["config"].(map[string]any)
	if c["on_done"] != true || c["on_error"] != false {
		t.Fatalf("%v", c)
	}
	sdDo(t, m, "POST", "/api/d/sounds/set", map[string]any{"on_error": true})
	_, o = sdDo(t, m, "GET", "/api/d/sounds", nil)
	c = o["config"].(map[string]any)
	if c["on_done"] != true || c["on_error"] != true {
		t.Fatal("partial update keeps the other flag")
	}
}
