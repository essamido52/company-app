package app

// C21: backend helpers for the two display settings: font size and always on top.
// The UI reads these values; nothing here draws anything.

import (
	"net/http"
)

type scUIPrefs struct {
	FontSize    int  `json:"font_size"`
	AlwaysOnTop bool `json:"always_on_top"`
	Saved       bool `json:"saved"`
}

const (
	scFontMin = 10
	scFontMax = 24
	scFontDef = 14
)

func scUIPrefsFile(g *Gateway) string { return scDataFile(g, "uiprefs.json") }

// scClampFont keeps the font size inside the readable range.
func scClampFont(n int) int {
	if n < scFontMin {
		return scFontMin
	}
	if n > scFontMax {
		return scFontMax
	}
	return n
}

func (g *Gateway) scLoadUIPrefs() scUIPrefs {
	p := scUIPrefs{FontSize: scFontDef}
	if err := readJSON(scUIPrefsFile(g), &p); err != nil {
		return p
	}
	p.Saved = true
	p.FontSize = scClampFont(p.FontSize)
	return p
}

func (g *Gateway) handleUIPrefs(w http.ResponseWriter, r *http.Request) {
	p := g.scLoadUIPrefs()
	if r.Method == "POST" {
		var in struct {
			FontSize    *int  `json:"font_size"`
			AlwaysOnTop *bool `json:"always_on_top"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		if in.FontSize != nil {
			p.FontSize = scClampFont(*in.FontSize)
		}
		if in.AlwaysOnTop != nil {
			p.AlwaysOnTop = *in.AlwaysOnTop
		}
		p.Saved = true
		if err := writeJSON(scUIPrefsFile(g), p); err != nil {
			writeErr(w, 400, "مقدرتش أحفظ إعدادات العرض")
			return
		}
	}
	out := map[string]any{"font_size": p.FontSize, "always_on_top": p.AlwaysOnTop, "min": scFontMin, "max": scFontMax}
	if !p.Saved {
		out["hint"] = "دي القيم الافتراضية. لما تغير حجم الخط أو التثبيت فوق، الاختيار بيتحفظ."
	}
	jsonOut(w, out)
}
