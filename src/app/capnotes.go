package app

// D25: model capability notes (context / vision / tools). Every field carries its
// SOURCE: "catalog" = real number fetched from the OpenRouter public catalog
// (only present if the user already fetched it), "name-heuristic" = guessed from
// the model id, "unknown" = nothing reliable.

import (
	"net/http"
	"regexp"
	"strings"
)

type sdCapField struct {
	Value  string `json:"value"`
	Source string `json:"source"`
}

type sdCapNote struct {
	Model    string     `json:"model"`
	Context  sdCapField `json:"context"`
	Vision   sdCapField `json:"vision"`
	Tools    sdCapField `json:"tools"`
	Category string     `json:"category,omitempty"`
}

var (
	sdVisionRe = regexp.MustCompile(`(?i)(vision|[-_]vl\b|[-_]vl[-_]|llava|pixtral|gpt-4o|gpt-4\.1|gemini|gemma-?3|llama-?4|claude|molmo|internvl)`)
	sdToolsRe  = regexp.MustCompile(`(?i)(gpt-4|gpt-5|gemini|claude|llama-?3\.[123]|llama-?4|qwen-?(2\.5|3)|mistral|mixtral|command-r|deepseek-?(v3|chat)|kimi|glm)`)
)

func sdCapNoteFor(model string, ctxByID map[string]int) sdCapNote {
	n := sdCapNote{Model: model, Context: sdCapField{"غير معروف", "unknown"}, Category: capCategory(model)}
	id := model
	if i := strings.Index(id, "|"); i >= 0 {
		id = id[i+1:]
	}
	if c, ok := ctxByID[id]; ok && c > 0 {
		n.Context = sdCapField{sdHumanCtx(c), "catalog"}
	}
	n.Vision = sdCapField{"غالبا لأ", "name-heuristic"}
	if sdVisionRe.MatchString(id) {
		n.Vision = sdCapField{"غالبا أه (حسب الاسم)", "name-heuristic"}
	}
	n.Tools = sdCapField{"غير معروف", "unknown"}
	if sdToolsRe.MatchString(id) {
		n.Tools = sdCapField{"غالبا بيدعم tools (حسب الاسم)", "name-heuristic"}
	}
	return n
}

func sdHumanCtx(c int) string {
	if c >= 1000 {
		return itoaSD(c/1000) + "K tokens"
	}
	return itoaSD(c) + " tokens"
}

func (g *Gateway) registerCapNotes(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/capnotes", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		ctxByID := map[string]int{}
		for _, m := range freeModels.c.models {
			id, _ := m["id"].(string)
			c, _ := m["context"].(int)
			ctxByID[id] = c
		}
		var ids []string
		for pid, ms := range g.Models {
			for _, m := range ms {
				ids = append(ids, pid+"|"+m)
			}
		}
		g.mu.Unlock()
		if q := r.URL.Query().Get("model"); q != "" {
			ids = []string{q}
		}
		if len(ids) == 0 {
			sdHint(w, "مفيش موديلات متحملة لسه. حدّث قائمة الموديلات الأول.", map[string]any{"notes": []sdCapNote{}})
			return
		}
		if len(ids) > 300 {
			ids = ids[:300]
		}
		var notes []sdCapNote
		for _, id := range sdSortedStrings(ids) {
			notes = append(notes, sdCapNoteFor(id, ctxByID))
		}
		jsonOut(w, map[string]any{"ok": true, "count": len(notes), "notes": notes, "catalog_loaded": len(ctxByID) > 0,
			"note": "كل حقل معاه مصدره. اللي مكتوب name-heuristic تخمين من الاسم، مش بيانات مؤكدة."})
	})
}
