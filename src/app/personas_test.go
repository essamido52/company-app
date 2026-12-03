package app

import "testing"

func TestStreamD_Personas(t *testing.T) {
	g := sdTestGW(t)
	m := sdMux(g)
	c, out := sdDo(t, m, "GET", "/api/d/personas", nil)
	if c != 200 || out["empty"] != true {
		t.Fatalf("empty state must be a neutral hint: %d %v", c, out)
	}
	if c, _ := sdDo(t, m, "POST", "/api/d/personas/save", map[string]string{"id": "bad id!", "system": "x"}); c != 400 {
		t.Fatal("bad id")
	}
	if c, _ := sdDo(t, m, "POST", "/api/d/personas/save", map[string]string{"id": "ok", "system": ""}); c != 400 {
		t.Fatal("empty system")
	}
	if c, _ := sdDo(t, m, "POST", "/api/d/personas/save", map[string]string{"id": "rev", "name": "مراجع", "system": "راجع الكود"}); c != 200 {
		t.Fatal("save")
	}
	_, out = sdDo(t, m, "POST", "/api/d/personas/save", map[string]string{"id": "rev", "system": "جديد"})
	if out["updated"] != true || out["count"] != float64(1) {
		t.Fatalf("%v", out)
	}
	ps, err := g.sdPersonasLoad()
	if err != nil || len(ps) != 1 || ps[0].System != "جديد" {
		t.Fatalf("%v %+v", err, ps)
	}
	if got := sdPersonaApply(ps[0], []Msg{{"user", "q"}}); len(got) != 2 || got[0].Role != "system" {
		t.Fatal("apply")
	}
	if c, _ := sdDo(t, m, "POST", "/api/d/personas/delete", map[string]string{"id": "nope"}); c != 404 {
		t.Fatal("delete missing")
	}
	if c, _ := sdDo(t, m, "POST", "/api/d/personas/delete", map[string]string{"id": "rev"}); c != 200 {
		t.Fatal("delete")
	}
	sdWriteFile(t, g.P.Root, "config/personas.json", "{broken")
	c, out = sdDo(t, m, "GET", "/api/d/personas", nil)
	if c != 200 || out["hint"] == nil {
		t.Fatalf("a broken file is a hint, not an error: %d %v", c, out)
	}
}
