package app

import "testing"

func TestStreamD_ItemNotes(t *testing.T) {
	g := sdTestGW(t)
	m := sdMux(g)
	if _, o := sdDo(t, m, "GET", "/api/d/item-notes?project=p", nil); o["empty"] != true {
		t.Fatal("hint")
	}
	if c, _ := sdDo(t, m, "POST", "/api/d/item-notes/save", map[string]any{"project": "../x", "item": 1, "note": "a"}); c != 400 {
		t.Fatal("name")
	}
	if c, _ := sdDo(t, m, "POST", "/api/d/item-notes/save", map[string]any{"project": "p", "item": 0, "note": "a"}); c != 400 {
		t.Fatal("item")
	}
	sdDo(t, m, "POST", "/api/d/item-notes/save", map[string]any{"project": "p", "item": 3, "note": " راجع ده "})
	_, o := sdDo(t, m, "GET", "/api/d/item-notes?project=p", nil)
	if o["notes"].(map[string]any)["3"] != "راجع ده" {
		t.Fatalf("%v", o)
	}
	_, o = sdDo(t, m, "POST", "/api/d/item-notes/save", map[string]any{"project": "p", "item": 3, "note": ""})
	if o["removed"] != true || len(g.sdNotesLoad("p")) != 0 {
		t.Fatal("empty note removes")
	}
}
