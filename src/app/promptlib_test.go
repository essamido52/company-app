package app

import (
	"reflect"
	"testing"
)

func TestStreamD_PromptLib(t *testing.T) {
	if v := sdPromptVars("اشرح {{topic}} لـ {{ who }} و {{topic}}"); !reflect.DeepEqual(v, []string{"topic", "who"}) {
		t.Fatalf("%v", v)
	}
	out, miss := sdPromptRender("hi {{a}} {{b}}", map[string]string{"a": "X"})
	if out != "hi X {{b}}" || !reflect.DeepEqual(miss, []string{"b"}) {
		t.Fatalf("%q %v", out, miss)
	}
	g := sdTestGW(t)
	m := sdMux(g)
	c, o := sdDo(t, m, "GET", "/api/d/prompts", nil)
	if c != 200 || o["empty"] != true {
		t.Fatal("empty hint")
	}
	if c, _ := sdDo(t, m, "POST", "/api/d/prompts/save", map[string]string{"id": "p1", "text": "قارن {{a}} و {{b}}"}); c != 200 {
		t.Fatal("save")
	}
	_, o = sdDo(t, m, "POST", "/api/d/prompts/render", map[string]any{"id": "p1", "vars": map[string]string{"a": "Go"}})
	if o["ok"] != false || o["missing"] == nil {
		t.Fatalf("%v", o)
	}
	_, o = sdDo(t, m, "POST", "/api/d/prompts/render", map[string]any{"id": "p1", "vars": map[string]string{"a": "Go", "b": "Rust"}})
	if o["ok"] != true || o["text"] != "قارن Go و Rust" {
		t.Fatalf("%v", o)
	}
	if c, _ := sdDo(t, m, "POST", "/api/d/prompts/render", map[string]any{"id": "zz"}); c != 404 {
		t.Fatal("404")
	}
}
