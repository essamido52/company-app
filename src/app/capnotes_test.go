package app

import "testing"

func TestStreamD_CapNotes(t *testing.T) {
	n := sdCapNoteFor("openrouter|meta-llama/llama-3.2-11b-vision-instruct:free", map[string]int{"meta-llama/llama-3.2-11b-vision-instruct:free": 131072})
	if n.Context.Source != "catalog" || n.Context.Value != "131K tokens" || n.Vision.Source != "name-heuristic" || n.Vision.Value == "غالبا لأ" {
		t.Fatalf("%+v", n)
	}
	n = sdCapNoteFor("p|tiny-model", nil)
	if n.Context.Source != "unknown" || n.Tools.Source != "unknown" || n.Vision.Value != "غالبا لأ" {
		t.Fatalf("%+v", n)
	}
	if sdCapNoteFor("p|whisper-large", nil).Category != "audio" {
		t.Fatal("category from capability.go")
	}
	g := sdTestGW(t)
	m := sdMux(g)
	if _, o := sdDo(t, m, "GET", "/api/d/capnotes", nil); o["empty"] != true {
		t.Fatal("hint when no models")
	}
	g.Models["p"] = []string{"b", "a"}
	_, o := sdDo(t, m, "GET", "/api/d/capnotes", nil)
	if o["count"] != float64(2) || o["notes"].([]any)[0].(map[string]any)["model"] != "p|a" {
		t.Fatalf("%v", o)
	}
}
