package app

// D17: provider icons: coloured initials, generated locally (no external assets).

import (
	"fmt"
	"hash/fnv"
	"html"
	"net/http"
	"strings"
)

type sdIcon struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Initials string `json:"initials"`
	BG       string `json:"bg"`
	FG       string `json:"fg"`
}

func sdInitials(name string) string {
	var out []rune
	for _, w := range strings.FieldsFunc(name, func(r rune) bool { return r == ' ' || r == '-' || r == '_' || r == '.' }) {
		out = append(out, []rune(strings.ToUpper(w))[0])
		if len(out) == 2 {
			break
		}
	}
	if len(out) == 1 {
		if rs := []rune(strings.ToUpper(name)); len(rs) > 1 {
			out = append(out, rs[1])
		}
	}
	if len(out) == 0 {
		return "?"
	}
	return string(out)
}

func sdIconFor(id, name string) sdIcon {
	if name == "" {
		name = id
	}
	h := fnv.New32a()
	h.Write([]byte(id))
	hue := float64(h.Sum32() % 360)
	r, g, b := sdHSL(hue, 0.55, 0.42)
	lum := 0.2126*float64(r) + 0.7152*float64(g) + 0.0722*float64(b)
	fg := "#ffffff"
	if lum > 160 {
		fg = "#111111"
	}
	return sdIcon{id, name, sdInitials(name), fmt.Sprintf("#%02x%02x%02x", r, g, b), fg}
}

func sdHSL(h, s, l float64) (uint8, uint8, uint8) {
	c := (1 - abs64(2*l-1)) * s
	hp := h / 60
	x := c * (1 - abs64(mod64(hp, 2)-1))
	var r, g, b float64
	switch int(hp) {
	case 0:
		r, g, b = c, x, 0
	case 1:
		r, g, b = x, c, 0
	case 2:
		r, g, b = 0, c, x
	case 3:
		r, g, b = 0, x, c
	case 4:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	m := l - c/2
	return uint8((r + m) * 255), uint8((g + m) * 255), uint8((b + m) * 255)
}

func abs64(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}
func mod64(a, b float64) float64 {
	for a >= b {
		a -= b
	}
	return a
}

func (i sdIcon) SVG() string {
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="32" height="32" viewBox="0 0 32 32"><rect width="32" height="32" rx="8" fill="%s"/><text x="16" y="21" font-family="sans-serif" font-size="13" font-weight="700" text-anchor="middle" fill="%s">%s</text></svg>`, i.BG, i.FG, html.EscapeString(i.Initials))
}

func (g *Gateway) registerProviderIcons(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/provider-icons", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		provs := append([]Provider(nil), g.Providers...)
		g.mu.Unlock()
		out := []sdIcon{}
		for _, p := range provs {
			out = append(out, sdIconFor(p.ID, p.Name))
		}
		if len(out) == 0 {
			sdHint(w, "مفيش مزودين متسجلين لسه.", map[string]any{"icons": out})
			return
		}
		jsonOut(w, map[string]any{"ok": true, "icons": out})
	})
	g.regAPI(mux, "/api/d/provider-icon.svg", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		name := id
		if p, ok := g.provByID(id); ok {
			name = p.Name
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte(sdIconFor(id, name).SVG()))
	})
}
