package app

// C21: backend helpers for the two display settings: font size and always on top.
// The UI reads these values; nothing here draws anything.

import (
	"net/http"
	"strings"
)

type scUIPrefs struct {
	FontSize    int  `json:"font_size"`
	AlwaysOnTop bool `json:"always_on_top"`
	Saved       bool `json:"saved"`
	// A18 (group 2 #26): the window geometry the page last saw. The page tries
	// to restore it; a browser tab is free to refuse, and nothing breaks then.
	// z234: الثيم اللي المستخدم اختاره. كان بيتنسى عند كل تشغيل.
	Theme string `json:"theme,omitempty"`
	WinW  int    `json:"win_w,omitempty"`
	WinH  int    `json:"win_h,omitempty"`
	WinX  int    `json:"win_x,omitempty"`
	WinY  int    `json:"win_y,omitempty"`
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
			FontSize    *int    `json:"font_size"`
			AlwaysOnTop *bool   `json:"always_on_top"`
			WinW        *int    `json:"win_w"`
			WinH        *int    `json:"win_h"`
			WinX        *int    `json:"win_x"`
			WinY        *int    `json:"win_y"`
			Theme       *string `json:"theme"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		if in.FontSize != nil {
			p.FontSize = scClampFont(*in.FontSize)
		}
		if in.AlwaysOnTop != nil {
			// the flag is saved only when the window really changed (or there is no window to change yet)
			if n, err := setWindowTopmost(*in.AlwaysOnTop); err != nil {
				writeErr(w, 400, err.Error())
				return
			} else if n == 0 && *in.AlwaysOnTop {
				writeErr(w, 400, "مالقيتش نافذة Zaynox مفتوحة كنافذة لوحدها. افتحه من الأيقونة مش من تبويب متصفح عادي.")
				return
			}
			p.AlwaysOnTop = *in.AlwaysOnTop
		}
		clampWin := func(v *int, lo, hi int) *int {
			if v != nil && (*v < lo || *v > hi) {
				return nil
			}
			return v
		}
		if v := clampWin(in.WinW, 200, 10000); v != nil {
			p.WinW = *v
		}
		if v := clampWin(in.WinH, 200, 10000); v != nil {
			p.WinH = *v
		}
		if v := clampWin(in.WinX, -10000, 10000); v != nil {
			p.WinX = *v
		}
		if v := clampWin(in.WinY, -10000, 10000); v != nil {
			p.WinY = *v
		}
		if in.Theme != nil {
			t := strings.TrimSpace(*in.Theme)
			if len([]rune(t)) > 40 {
				writeErr(w, 400, "اسم الثيم طويل")
				return
			}
			p.Theme = t
		}
		p.Saved = true
		if err := writeJSON(scUIPrefsFile(g), p); err != nil {
			writeErr(w, 400, "مقدرتش أحفظ إعدادات العرض")
			return
		}
	}
	out := map[string]any{"font_size": p.FontSize, "always_on_top": p.AlwaysOnTop, "min": scFontMin, "max": scFontMax}
	if p.Theme != "" {
		out["theme"] = p.Theme
	}
	if p.WinW > 0 && p.WinH > 0 {
		out["window"] = map[string]int{"w": p.WinW, "h": p.WinH, "x": p.WinX, "y": p.WinY}
	}
	if !p.Saved {
		out["hint"] = "دي القيم الافتراضية. لما تغير حجم الخط أو التثبيت فوق، الاختيار بيتحفظ."
	}
	jsonOut(w, out)
}
