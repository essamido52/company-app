package app

// Item 46 (coverage map): "what you may have forgotten" for ONE project. Every hint comes
// from the project's own files (no model call, no request spent, nothing written): a missing
// README, tests, .gitignore, run instructions, an env example when the code reads env vars,
// leftover TODO/FIXME markers, secrets-looking lines. Each hint names the file that proves it.

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type forgotItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Why   string `json:"why"`
}

var (
	forgotEnvRe    = regexp.MustCompile(`os\.Getenv\(|process\.env\.|os\.environ|getenv\(`)
	forgotSecretRe = regexp.MustCompile(`(?i)(api[_-]?key|secret|password|token)\s*[:=]\s*["'][A-Za-z0-9_\-]{16,}["']`)
	forgotTodoRe   = regexp.MustCompile(`\b(TODO|FIXME|XXX)\b`)
)

func forgottenInProject(dir string) []forgotItem {
	var out []forgotItem
	add := func(id, t, why string) { out = append(out, forgotItem{id, t, why}) }
	has := func(names ...string) bool {
		for _, n := range names {
			if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
				return true
			}
		}
		return false
	}
	var code, tests, todos, envUse, secrets int
	secretFile := ""
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "vendor", ".venv", "dist", "build", ".zaynox":
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		switch ext {
		case ".go", ".js", ".ts", ".tsx", ".jsx", ".py", ".rs", ".java", ".rb", ".php", ".cs":
		default:
			return nil
		}
		code++
		n := d.Name()
		if strings.HasSuffix(n, "_test.go") || strings.Contains(n, ".test.") || strings.Contains(n, ".spec.") || strings.HasPrefix(n, "test_") || strings.HasSuffix(n, "_test.py") {
			tests++
		}
		if info, e := d.Info(); e != nil || info.Size() > 512<<10 {
			return nil
		}
		b, e := os.ReadFile(p)
		if e != nil {
			return nil
		}
		s := string(b)
		if forgotTodoRe.MatchString(s) {
			todos++
		}
		if forgotEnvRe.MatchString(s) {
			envUse++
		}
		if secrets == 0 && forgotSecretRe.MatchString(s) {
			secrets++
			secretFile, _ = filepath.Rel(dir, p)
		}
		return nil
	})
	if code == 0 {
		return out // an empty project has nothing to be forgotten yet
	}
	if !has("README.md", "README", "readme.md") {
		add("readme", "مفيش README", "مفيش ملف README.md في المشروع: حد يفتحه مش هيعرف يشغله إزاي")
	}
	if tests == 0 {
		add("tests", "مفيش اختبارات", "فيه "+itoa(code)+" ملف كود ومفيش ولا ملف اختبار")
	}
	if !has(".gitignore") {
		add("gitignore", "مفيش .gitignore", "من غيره ملفات مؤقتة أو سرية ممكن تتحفظ مع المشروع")
	}
	if envUse > 0 && !has(".env.example", ".env.sample", "env.example") {
		add("envexample", "مفيش مثال للمتغيرات", itoa(envUse)+" ملف بيقرا environment variables ومفيش .env.example يقول إيه المطلوب")
	}
	if secrets > 0 {
		add("secret", "سطر شكله مفتاح سري داخل الكود", "في الملف "+secretFile+": شيله من الكود وحطه في متغير بيئة")
	}
	if todos > 0 {
		add("todo", "فيه TODO/FIXME متسابين", itoa(todos)+" ملف فيه علامات شغل ناقص")
	}
	if !has("SPEC.md") {
		add("spec", "مفيش SPEC.md", "المواصفات مش مكتوبة، فالبرنامج مش هيقدر يراجع الشغل عليها")
	}
	return out
}

func (g *Gateway) registerForgotten(mux *http.ServeMux) {
	g.regAPI(mux, "/api/project/forgotten", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("project")
		if !g.okProject(w, p) {
			return
		}
		dir := g.projectDir(p)
		if _, err := os.Stat(dir); err != nil {
			writeErr(w, 404, "المشروع مش موجود")
			return
		}
		items := forgottenInProject(dir)
		if items == nil {
			items = []forgotItem{}
		}
		jsonOut(w, map[string]any{"ok": true, "items": items, "note": "من ملفات المشروع نفسها بس: مفيش طلب موديل ولا حاجة اتكتبت"})
	})
}
