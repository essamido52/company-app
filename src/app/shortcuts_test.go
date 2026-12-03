package app

import "testing"

func TestStreamD_Shortcuts(t *testing.T) {
	list, conf := sdMergeShortcuts(nil)
	if len(list) != len(sdDefaultShortcuts) || len(conf) != 0 {
		t.Fatalf("defaults must be conflict free: %v", conf)
	}
	list, conf = sdMergeShortcuts(map[string]string{"stop": "ctrl + k"})
	if len(conf) != 1 {
		t.Fatalf("conflict expected: %v", conf)
	}
	for _, s := range list {
		if s.ID == "stop" && s.Keys != "ctrl + k" {
			t.Fatal("override applied")
		}
	}
	g := sdTestGW(t)
	m := sdMux(g)
	if c, _ := sdDo(t, m, "POST", "/api/d/shortcuts/set", map[string]any{"id": "nope", "keys": "x"}); c != 404 {
		t.Fatal("unknown id")
	}
	_, o := sdDo(t, m, "POST", "/api/d/shortcuts/set", map[string]any{"id": "stop", "keys": "Ctrl+K"})
	if len(o["conflicts"].([]any)) != 1 {
		t.Fatalf("%v", o)
	}
	_, o = sdDo(t, m, "POST", "/api/d/shortcuts/set", map[string]any{"id": "stop", "keys": ""})
	if len(o["conflicts"].([]any)) != 0 {
		t.Fatal("reset to default")
	}
}
