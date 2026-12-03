package app

// H3: named multi-step recipes saved in data/recipes.json. Prompt steps reuse
// the prompt library (promptlib.go) by id, so prompt text is never stored twice.

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type rcStep struct {
	Kind   string            `json:"kind"` // prompt, engine, command
	Params map[string]string `json:"params"`
}

type rcRecipe struct {
	Name  string   `json:"name"`
	Steps []rcStep `json:"steps"`
}

type rcStepResult struct {
	Step  int    `json:"step"`
	Kind  string `json:"kind"`
	OK    bool   `json:"ok"`
	Note  string `json:"note"`
	Error string `json:"error,omitempty"`
}

// rcRunEngine and rcRunCommand are swapped in tests.
var (
	rcRunEngine = func(g *Gateway, project string) (string, error) {
		e := g.engine()
		if e.Busy() {
			return "المشروع " + project + " شغال دلوقتي", nil
		}
		if err := e.Start(project); err != nil {
			return "", err
		}
		return "بدأت دورة شغل على " + project, nil
	}
	rcRunCommand = func(g *Gateway, project, name string, args []string) (string, error) {
		dir, err := scProjectDir(g, project)
		if err != nil {
			return "", err
		}
		res, err := scRunLogged(context.Background(), dir, g.P.Logs(), 2*time.Minute, name, args)
		if err != nil {
			return "", err
		}
		return res.Message, nil
	}
)

func (g *Gateway) rcPath() string { return filepath.Join(g.P.Data(), "recipes.json") }

func (g *Gateway) rcLoad() []rcRecipe {
	var f struct {
		Recipes []rcRecipe `json:"recipes"`
	}
	if readJSON(g.rcPath(), &f) != nil {
		return nil
	}
	return f.Recipes
}

// rcValidate checks the recipe shape and every step's parameters.
func (g *Gateway) rcValidate(r rcRecipe) []string {
	var p []string
	if !sdPersonaIDRe.MatchString(r.Name) {
		p = append(p, "الاسم لازم حروف إنجليزي وأرقام وشرطة (لحد 40)")
	}
	if len(r.Steps) == 0 {
		p = append(p, "الوصفة محتاجة خطوة واحدة على الأقل")
	}
	for i, s := range r.Steps {
		n := i + 1
		switch s.Kind {
		case "prompt":
			if s.Params["id"] == "" {
				p = append(p, stepMsg(n, "محتاج param اسمه id (من مكتبة الـ prompts)"))
			}
		case "engine":
			if !scValidProject(s.Params["project"]) {
				p = append(p, stepMsg(n, "محتاج project سليم"))
			}
		case "command":
			if !scValidProject(s.Params["project"]) || s.Params["command"] == "" {
				p = append(p, stepMsg(n, "محتاج project وcommand"))
			}
		default:
			p = append(p, stepMsg(n, "نوع الخطوة لازم prompt أو engine أو command"))
		}
	}
	return p
}

func stepMsg(n int, m string) string {
	return "خطوة " + strconv.Itoa(n) + ": " + m
}

func (g *Gateway) rcRunStep(n int, s rcStep) rcStepResult {
	res := rcStepResult{Step: n, Kind: s.Kind}
	fail := func(m string) rcStepResult { res.Error = m; return res }
	switch s.Kind {
	case "prompt":
		ps, err := g.sdPromptsLoad()
		if err != nil {
			return fail(err.Error())
		}
		for _, p := range ps {
			if p.ID != s.Params["id"] {
				continue
			}
			vars := map[string]string{}
			for k, v := range s.Params {
				if strings.HasPrefix(k, "var_") {
					vars[strings.TrimPrefix(k, "var_")] = v
				}
			}
			text, miss := sdPromptRender(p.Text, vars)
			if len(miss) > 0 {
				return fail("ناقص متغيرات: " + strings.Join(miss, ", ") + " (ابعتها كـ var_<اسم>)")
			}
			res.OK, res.Note = true, text
			return res
		}
		return fail("الـ prompt ده مش موجود في المكتبة")
	case "engine":
		note, err := rcRunEngine(g, s.Params["project"])
		if err != nil {
			return fail(err.Error())
		}
		res.OK, res.Note = true, note
	case "command":
		note, err := rcRunCommand(g, s.Params["project"], s.Params["command"], strings.Fields(s.Params["args"]))
		if err != nil {
			return fail(err.Error())
		}
		res.OK, res.Note = true, note
	default:
		return fail("نوع خطوة مش معروف")
	}
	return res
}

func (g *Gateway) registerRecipes(mux *http.ServeMux) {
	g.regAPI(mux, "/api/recipes", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			rs := g.rcLoad()
			if len(rs) == 0 {
				sdHint(w, "مفيش وصفات محفوظة. اعمل وصفة بخطوات من نوع prompt أو engine أو command.", map[string]any{"recipes": []any{}})
				return
			}
			jsonOut(w, map[string]any{"ok": true, "count": len(rs), "recipes": rs})
		case http.MethodPost:
			var in rcRecipe
			if sdDecode(r, &in) != nil {
				writeErr(w, 400, "الطلب مش JSON سليم")
				return
			}
			if p := g.rcValidate(in); len(p) > 0 {
				w.WriteHeader(400)
				jsonOut(w, map[string]any{"ok": false, "problems": p})
				return
			}
			rs := g.rcLoad()
			found := false
			for i := range rs {
				if rs[i].Name == in.Name {
					rs[i], found = in, true
				}
			}
			if !found {
				rs = append(rs, in)
			}
			sort.Slice(rs, func(i, j int) bool { return rs[i].Name < rs[j].Name })
			_ = os.MkdirAll(g.P.Data(), 0o755)
			if writeJSON(g.rcPath(), map[string]any{"recipes": rs}) != nil {
				writeErr(w, 500, "مقدرتش أحفظ")
				return
			}
			jsonOut(w, map[string]any{"ok": true, "updated": found})
		default:
			writeErr(w, 405, "GET أو POST بس")
		}
	})
	g.regAPI(mux, "/api/recipes/run", func(w http.ResponseWriter, r *http.Request) {
		if !sdPost(w, r) {
			return
		}
		var in struct {
			Name string `json:"name"`
		}
		if sdDecode(r, &in) != nil || in.Name == "" {
			writeErr(w, 400, "محتاج name")
			return
		}
		for _, rc := range g.rcLoad() {
			if rc.Name != in.Name {
				continue
			}
			var results []rcStepResult
			ok := true
			for i, s := range rc.Steps {
				sr := g.rcRunStep(i+1, s)
				results = append(results, sr)
				if !sr.OK {
					ok = false
					break // later steps depend on earlier ones
				}
			}
			jsonOut(w, map[string]any{"ok": ok, "name": rc.Name, "results": results, "stopped_early": !ok && len(results) < len(rc.Steps)})
			return
		}
		writeErr(w, 404, "الوصفة دي مش موجودة")
	})
}
