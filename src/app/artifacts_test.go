package app

import (
	"reflect"
	"testing"
)

func TestStreamD_Artifacts(t *testing.T) {
	evs := []Event{
		{Kind: "write", Item: 2, Text: "كتب: b.go, a.go"},
		{Kind: "write", Item: 1, Text: "كتب: main.go"},
		{Kind: "write", Item: 2, Text: "كتب: a.go, c.go"},
		{Kind: "info", Item: 1, Text: "كتب: ignored.go"},
		{Kind: "write", Item: 3, Text: "something else"},
	}
	got := sdArtifactsFrom(evs)
	want := []sdArtifact{{1, []string{"main.go"}}, {2, []string{"a.go", "b.go", "c.go"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
}

func TestStreamD_ArtifactsHTTP(t *testing.T) {
	g := sdTestGW(t)
	m := sdMux(g)
	if _, o := sdDo(t, m, "GET", "/api/d/artifacts?project=p", nil); o["empty"] != true {
		t.Fatal("no Mem is a hint")
	}
	mem, err := OpenMemory(g.P.Root)
	if err != nil {
		t.Fatal(err)
	}
	defer mem.Close()
	g.Mem = mem
	if _, o := sdDo(t, m, "GET", "/api/d/artifacts?project=p", nil); o["empty"] != true {
		t.Fatal("no events is a hint")
	}
	e := &Engine{g: g}
	e.emit("p", "write", "r", "m", 4, "كتب: x.go, y.go")
	e.emit("p", "info", "r", "m", 4, "noise")
	e.emit("other", "write", "r", "m", 9, "كتب: z.go")
	c, o := sdDo(t, m, "GET", "/api/d/artifacts?project=p", nil)
	if c != 200 || o["count"] != float64(1) {
		t.Fatalf("%d %v", c, o)
	}
	it := o["items"].([]any)[0].(map[string]any)
	if it["item"] != float64(4) || len(it["files"].([]any)) != 2 {
		t.Fatalf("%v", it)
	}
}
