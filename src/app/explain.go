package app

// D8: code explain. Builds a ready Arabic prompt for one project file. It does not
// call any model itself.

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

var sdLangByExt = map[string]string{".go": "Go", ".py": "Python", ".js": "JavaScript", ".ts": "TypeScript", ".tsx": "TypeScript React", ".jsx": "JavaScript React", ".html": "HTML", ".css": "CSS", ".java": "Java", ".c": "C", ".cpp": "C++", ".rs": "Rust", ".sh": "Shell", ".json": "JSON", ".md": "Markdown", ".sql": "SQL", ".php": "PHP"}

const sdExplainMax = 60000

func sdExplainPrompt(root, rel string) (map[string]any, error) {
	rel = filepath.ToSlash(filepath.Clean(rel))
	if rel == "" || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) || strings.Contains(rel, ":") {
		return nil, errors.New("مسار الملف مش سليم")
	}
	full := filepath.Join(root, filepath.FromSlash(rel))
	if real, err := filepath.EvalSymlinks(full); err == nil {
		rr, _ := filepath.EvalSymlinks(root)
		if !strings.HasPrefix(real, rr+string(filepath.Separator)) {
			return nil, errors.New("الملف خارج المشروع")
		}
	}
	st, err := os.Stat(full)
	if err != nil || st.IsDir() {
		return nil, errors.New("الملف مش موجود")
	}
	if !sdIsText(full) {
		return nil, errors.New("الملف ده مش نصي، مينفعش يتشرح")
	}
	b, err := os.ReadFile(full)
	if err != nil {
		return nil, errors.New("مقدرتش أقرا الملف")
	}
	src, trunc := string(b), false
	if len(b) > sdExplainMax {
		src, trunc = string(b[:sdExplainMax]), true
	}
	lang := sdLangByExt[strings.ToLower(filepath.Ext(rel))]
	if lang == "" {
		lang = "نص/كود"
	}
	var p strings.Builder
	p.WriteString("اشرحلي الملف ده بالعربي المصري بشكل بسيط. اذكر: الغرض منه، أهم الدوال أو الأجزاء، وأي حاجة غريبة أو خطرة.\n")
	p.WriteString("الملف: " + rel + " (" + lang + ")\n")
	if trunc {
		p.WriteString("(الملف طويل، ده أول 60000 حرف بس)\n")
	}
	p.WriteString("\n```\n" + src + "\n```\n")
	return map[string]any{"ok": true, "file": rel, "language": lang, "lines": strings.Count(src, "\n") + 1, "truncated": trunc, "prompt": p.String()}, nil
}

func (g *Gateway) registerExplain(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/explain", func(w http.ResponseWriter, r *http.Request) {
		name, file := r.URL.Query().Get("project"), r.URL.Query().Get("file")
		if name == "" || file == "" {
			sdHint(w, "اختار مشروع وملف (project= و file=)", nil)
			return
		}
		dir, ok := g.sdProjectDir(w, name)
		if !ok {
			return
		}
		out, err := sdExplainPrompt(dir, file)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		jsonOut(w, out)
	})
}
