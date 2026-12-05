package app

// D14: project stats: lines, files, languages.

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type sdLangStat struct {
	Language string `json:"language"`
	Files    int    `json:"files"`
	Lines    int    `json:"lines"`
}

func sdProjectStats(root string) (files, lines int, langs []sdLangStat) {
	by := map[string]*sdLangStat{}
	sdWalk(root, func(p, rel string, size int64) {
		files++
		if size > 2<<20 || !sdIsText(p) {
			return
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return
		}
		n := bytes.Count(b, []byte("\n"))
		if len(b) > 0 && b[len(b)-1] != '\n' {
			n++
		}
		lines += n
		ext := strings.ToLower(filepath.Ext(rel))
		l := sdLangByExt[ext]
		if l == "" {
			l = "تانية"
		}
		s := by[l]
		if s == nil {
			s = &sdLangStat{Language: l}
			by[l] = s
		}
		s.Files++
		s.Lines += n
	})
	for _, s := range by {
		langs = append(langs, *s)
	}
	sort.Slice(langs, func(i, j int) bool { return langs[i].Lines > langs[j].Lines })
	return
}

func (g *Gateway) registerProjectStats(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/project-stats", func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("project")
		if name == "" {
			sdHint(w, "اختار مشروع الأول (project=)", nil)
			return
		}
		dir, ok := g.sdProjectDir(w, name)
		if !ok {
			return
		}
		f, l, langs := sdProjectStats(dir)
		out := map[string]any{"ok": true, "files": f, "lines": l, "languages": langs}
		// 131: the real completion of the plan, counted from the plan items themselves.
		// No plan means no percentage, not 100%.
		if g.Mem != nil {
			if a, t, err := g.Mem.Progress(name); err == nil && t > 0 {
				out["plan"] = map[string]any{"accepted": a, "total": t, "percent": a * 100 / t}
			}
		}
		jsonOut(w, out)
	})
}
