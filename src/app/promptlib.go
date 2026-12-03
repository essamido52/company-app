package app

// D5: saved prompts with {{variables}}.

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type sdPrompt struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Text  string `json:"text"`
}

var sdVarRe = regexp.MustCompile(`\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\s*\}\}`)

func sdPromptVars(text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range sdVarRe.FindAllStringSubmatch(text, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	return out
}

// sdPromptRender fills variables. Missing ones are returned so the UI can ask for them.
func sdPromptRender(text string, vars map[string]string) (string, []string) {
	var missing []string
	out := sdVarRe.ReplaceAllStringFunc(text, func(s string) string {
		name := sdVarRe.FindStringSubmatch(s)[1]
		v, ok := vars[name]
		if !ok {
			missing = append(missing, name)
			return s
		}
		return v
	})
	return out, missing
}

func (g *Gateway) sdPromptPath() string { return filepath.Join(g.P.Data(), "promptlib.json") }

func (g *Gateway) sdPromptsLoad() ([]sdPrompt, error) {
	var f struct {
		Prompts []sdPrompt `json:"prompts"`
	}
	if err := readJSON(g.sdPromptPath(), &f); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, errors.New("ملف المكتبة مش مفهوم")
	}
	return f.Prompts, nil
}

func (g *Gateway) registerPromptLib(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/prompts", func(w http.ResponseWriter, r *http.Request) {
		ps, err := g.sdPromptsLoad()
		if err != nil {
			sdHint(w, err.Error(), map[string]any{"prompts": []any{}})
			return
		}
		if len(ps) == 0 {
			sdHint(w, "المكتبة فاضية. احفظ أول prompt وحط فيه متغيرات زي {{اسم}} بالإنجليزي مثلا {{topic}}.", map[string]any{"prompts": []any{}})
			return
		}
		type row struct {
			sdPrompt
			Vars []string `json:"vars"`
		}
		var rows []row
		for _, p := range ps {
			rows = append(rows, row{p, sdPromptVars(p.Text)})
		}
		jsonOut(w, map[string]any{"ok": true, "count": len(rows), "prompts": rows})
	})
	g.regAPI(mux, "/api/d/prompts/save", func(w http.ResponseWriter, r *http.Request) {
		if !sdPost(w, r) {
			return
		}
		var p sdPrompt
		if sdDecode(r, &p) != nil || !sdPersonaIDRe.MatchString(p.ID) || strings.TrimSpace(p.Text) == "" {
			writeErr(w, 400, "محتاج id (حروف وأرقام) ونص")
			return
		}
		ps, err := g.sdPromptsLoad()
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		found := false
		for i := range ps {
			if ps[i].ID == p.ID {
				ps[i], found = p, true
			}
		}
		if !found {
			ps = append(ps, p)
		}
		sort.Slice(ps, func(i, j int) bool { return ps[i].ID < ps[j].ID })
		if writeJSON(g.sdPromptPath(), map[string]any{"prompts": ps}) != nil {
			writeErr(w, 500, "مقدرتش أحفظ")
			return
		}
		jsonOut(w, map[string]any{"ok": true, "updated": found, "vars": sdPromptVars(p.Text)})
	})
	g.regAPI(mux, "/api/d/prompts/render", func(w http.ResponseWriter, r *http.Request) {
		if !sdPost(w, r) {
			return
		}
		var in struct {
			ID   string
			Vars map[string]string
		}
		if sdDecode(r, &in) != nil {
			writeErr(w, 400, "الطلب مش JSON سليم")
			return
		}
		ps, _ := g.sdPromptsLoad()
		for _, p := range ps {
			if p.ID == in.ID {
				text, miss := sdPromptRender(p.Text, in.Vars)
				jsonOut(w, map[string]any{"ok": len(miss) == 0, "text": text, "missing": miss})
				return
			}
		}
		writeErr(w, 404, "الـ prompt ده مش موجود")
	})
}
