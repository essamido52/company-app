package app

// C20: a scratchpad per project. Plain markdown in data/notes/<project>.md.

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const scNotesMax = 200 * 1024

func scNotesPath(g *Gateway, project string) string {
	return filepath.Join(g.P.Data(), "notes", project+".md")
}

// scNotesApply writes the note: append keeps what is there, replace overwrites.
func scNotesApply(path, text, mode string) (int, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 0, err
	}
	cur, _ := os.ReadFile(path)
	body := text
	if mode != "replace" {
		if len(cur) > 0 {
			body = strings.TrimRight(string(cur), "\n") + "\n\n" + text
		}
	}
	if len(body) > scNotesMax {
		body = body[:scNotesMax]
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		return 0, err
	}
	return len(body), nil
}

func (g *Gateway) handleNotes(w http.ResponseWriter, r *http.Request) {
	var project string
	if r.Method == "POST" {
		var in struct {
			Project string `json:"project"`
			Text    string `json:"text"`
			Mode    string `json:"mode"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		project = in.Project
		if !scValidProject(project) {
			writeErr(w, 400, "اسم المشروع غير سليم")
			return
		}
		path := scNotesPath(g, project)
		n, err := scNotesApply(path, in.Text, in.Mode)
		if err != nil {
			writeErr(w, 400, "مقدرتش أكتب الملاحظات")
			return
		}
		b, _ := os.ReadFile(path)
		jsonOut(w, map[string]any{"ok": true, "path": path, "bytes": n, "content": string(b), "message": "الملاحظات اتحفظت"})
		return
	}
	project = r.URL.Query().Get("project")
	if project == "" {
		ents, _ := os.ReadDir(filepath.Join(g.P.Data(), "notes"))
		var names []string
		for _, e := range ents {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
				names = append(names, strings.TrimSuffix(e.Name(), ".md"))
			}
		}
		out := map[string]any{"projects": names, "count": len(names)}
		if len(names) == 0 {
			out["hint"] = "مفيش ملاحظات محفوظة لسه."
		}
		jsonOut(w, out)
		return
	}
	if !scValidProject(project) {
		writeErr(w, 400, "اسم المشروع غير سليم")
		return
	}
	b, err := os.ReadFile(scNotesPath(g, project))
	if err != nil {
		jsonOut(w, map[string]any{"project": project, "content": "", "hint": "مفيش ملاحظات للمشروع ده لسه. اكتب أول سطر."})
		return
	}
	jsonOut(w, map[string]any{"project": project, "content": string(b), "bytes": len(b)})
}
