package app

import "testing"

func TestStreamCUIPrefsClamp(t *testing.T) {
	if scClampFont(2) != scFontMin {
		t.Fatalf("small font not clamped: %d", scClampFont(2))
	}
	if scClampFont(99) != scFontMax {
		t.Fatalf("big font not clamped: %d", scClampFont(99))
	}
	if scClampFont(16) != 16 {
		t.Fatal("a normal size must stay as it is")
	}
}

func TestStreamCUIPrefsHandler(t *testing.T) {
	g := testGW(t)
	code, out := scGet(t, g, "/api/uiprefs")
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	if out["font_size"] != float64(scFontDef) {
		t.Fatalf("default font = %v", out["font_size"])
	}
	if out["hint"] == nil {
		t.Fatal("unsaved prefs should carry a neutral hint")
	}
	code, out = scPost(t, g, "/api/uiprefs", map[string]any{"font_size": 30, "always_on_top": true})
	if code != 200 {
		t.Fatalf("save: %d %v", code, out)
	}
	if out["font_size"] != float64(scFontMax) || out["always_on_top"] != true {
		t.Fatalf("saved = %v", out)
	}
	p := g.scLoadUIPrefs()
	if p.FontSize != scFontMax || !p.AlwaysOnTop || !p.Saved {
		t.Fatalf("reloaded = %+v", p)
	}
}
