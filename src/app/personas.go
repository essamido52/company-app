package app

// D4: custom personas defined in config/personas.json instead of a fixed structure.

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type sdPersona struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	System string `json:"system"`
	Model  string `json:"model,omitempty"`
}

var sdPersonaIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

func (g *Gateway) sdPersonaPath() string { return filepath.Join(g.P.Config(), "personas.json") }

func (g *Gateway) sdPersonasLoad() ([]sdPersona, error) {
	var f struct {
		Personas []sdPersona `json:"personas"`
	}
	if err := readJSON(g.sdPersonaPath(), &f); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, errors.New("ملف personas.json مش مفهوم، راجع الصياغة")
	}
	return f.Personas, nil
}

func (g *Gateway) sdPersonasSave(ps []sdPersona) error {
	sort.Slice(ps, func(i, j int) bool { return ps[i].ID < ps[j].ID })
	return writeJSON(g.sdPersonaPath(), map[string]any{"personas": ps})
}

func sdPersonaValid(p sdPersona) error {
	if !sdPersonaIDRe.MatchString(p.ID) {
		return errors.New("الـ id حروف إنجليزي وأرقام و - و _ بس (لحد 40)")
	}
	if strings.TrimSpace(p.System) == "" {
		return errors.New("لازم تكتب تعليمات الدور (system)")
	}
	return nil
}

func sdPersonaApply(p sdPersona, msgs []Msg) []Msg {
	return append([]Msg{{"system", p.System}}, msgs...)
}

func (g *Gateway) registerPersonas(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/personas", func(w http.ResponseWriter, r *http.Request) {
		ps, err := g.sdPersonasLoad()
		if err != nil {
			sdHint(w, err.Error(), map[string]any{"personas": []sdPersona{}})
			return
		}
		if len(ps) == 0 {
			sdHint(w, "لسه مفيش personas. ضيف واحد من الزرار أو من ملف config/personas.json.", map[string]any{"personas": []sdPersona{}})
			return
		}
		jsonOut(w, map[string]any{"ok": true, "count": len(ps), "personas": ps})
	})
	g.regAPI(mux, "/api/d/personas/save", func(w http.ResponseWriter, r *http.Request) {
		if !sdPost(w, r) {
			return
		}
		var p sdPersona
		if sdDecode(r, &p) != nil {
			writeErr(w, 400, "الطلب مش JSON سليم")
			return
		}
		if err := sdPersonaValid(p); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		ps, err := g.sdPersonasLoad()
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		replaced := false
		for i := range ps {
			if ps[i].ID == p.ID {
				ps[i], replaced = p, true
			}
		}
		if !replaced {
			ps = append(ps, p)
		}
		if err := g.sdPersonasSave(ps); err != nil {
			writeErr(w, 500, "مقدرتش أحفظ الملف")
			return
		}
		jsonOut(w, map[string]any{"ok": true, "updated": replaced, "count": len(ps)})
	})
	g.regAPI(mux, "/api/d/personas/delete", func(w http.ResponseWriter, r *http.Request) {
		if !sdPost(w, r) {
			return
		}
		var in struct{ ID string }
		if sdDecode(r, &in) != nil {
			writeErr(w, 400, "الطلب مش JSON سليم")
			return
		}
		ps, err := g.sdPersonasLoad()
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		var keep []sdPersona
		for _, p := range ps {
			if p.ID != in.ID {
				keep = append(keep, p)
			}
		}
		if len(keep) == len(ps) {
			writeErr(w, 404, "الدور ده مش موجود")
			return
		}
		if err := g.sdPersonasSave(keep); err != nil {
			writeErr(w, 500, "مقدرتش أحفظ الملف")
			return
		}
		jsonOut(w, map[string]any{"ok": true, "count": len(keep)})
	})
}
