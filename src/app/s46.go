package app

// Item 46 (coverage map): "what you may have forgotten" for ONE project. Every hint comes
// from the project's own files (no model call, no request spent, nothing written): a missing
// README, tests, .gitignore, run instructions, an env example when the code reads env vars,
// leftover TODO/FIXME markers, secrets-looking lines. Each hint names the file that proves it.

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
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
	var codeText strings.Builder // the code itself, for the declared-but-unused check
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
		if codeText.Len() < 4<<20 {
			codeText.WriteString(s)
			codeText.WriteString("\n")
		}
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
	if unused := forgotUnusedDeps(dir, codeText.String()); len(unused) > 0 {
		add("unuseddep", "حزم متسجلة ومش مستخدمة", strings.Join(unused, "، ")+": مكتوبة في ملف الحزم ومش لاقيها في الكود")
	}
	if !has("SPEC.md") {
		add("spec", "مفيش SPEC.md", "المواصفات مش مكتوبة، فالبرنامج مش هيقدر يراجع الشغل عليها")
	}
	if gaps := forgotIdeaGaps(dir, codeText.String()); len(gaps) > 0 {
		add("idea", "حاجات المشروع بيقول إنها فيه ومش لاقيها في الكود", strings.Join(gaps, "، "))
	}
	return out
}

// forgotUnusedDeps reads the declared dependencies from package.json and
// requirements.txt and returns the ones the code never mentions. It is a hint, not a
// verdict: a package loaded at run time by name (a plugin, a CLI tool) can be real
// without being imported, so the wording says "not found in the code".
func forgotUnusedDeps(dir, code string) []string {
	var declared []string
	if b, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
		var pj struct {
			Dependencies    map[string]string `json:"dependencies"`
			DevDependencies map[string]string `json:"devDependencies"`
		}
		if json.Unmarshal(b, &pj) == nil {
			for k := range pj.Dependencies {
				declared = append(declared, k)
			}
			for k := range pj.DevDependencies {
				declared = append(declared, k)
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "requirements.txt")); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-") {
				continue
			}
			name := line
			for _, sep := range []string{"==", ">=", "<=", "~=", "[", " ", ";"} {
				if i := strings.Index(name, sep); i > 0 {
					name = name[:i]
				}
			}
			if name != "" {
				declared = append(declared, name)
			}
		}
	}
	var unused []string
	seen := map[string]bool{}
	for _, d := range declared {
		if seen[d] || len(d) < 2 {
			continue
		}
		seen[d] = true
		// the import of a package always spells its name; a scoped npm name counts by its base
		base := d
		if i := strings.LastIndex(base, "/"); i >= 0 {
			base = base[i+1:]
		}
		if !strings.Contains(code, base) {
			unused = append(unused, d)
		}
	}
	sort.Strings(unused)
	if len(unused) > 6 {
		unused = append(unused[:6], "و"+itoa(len(unused)-6)+" كمان")
	}
	return unused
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

// forgotIdeaGaps is the closest thing to "understanding the idea" without a model: the
// idea is what the project wrote down about itself. It reads the bullets of README.md and
// SPEC.md (the list of what the project promises) and names the ones whose words appear
// nowhere in the code, so a feature that was described and never built is said out loud.
// Arabic-only bullets are skipped on purpose: code spells them in English or not at all,
// so matching them would report a gap for every Arabic line.
func forgotIdeaGaps(dir, code string) []string {
	var text string
	for _, n := range []string{"README.md", "README", "readme.md", "SPEC.md"} {
		if b, err := os.ReadFile(filepath.Join(dir, n)); err == nil {
			text += string(b) + "\n"
		}
	}
	if text == "" {
		return nil
	}
	lower := strings.ToLower(code)
	var gaps []string
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		l := strings.TrimSpace(line)
		if !(strings.HasPrefix(l, "- ") || strings.HasPrefix(l, "* ") || forgotNumRe.MatchString(l)) {
			continue
		}
		l = strings.TrimLeft(l, "-*0123456789.) ")
		words := forgotIdeaWords(l)
		if len(words) == 0 {
			continue
		}
		found := false
		for _, w := range words {
			if strings.Contains(lower, w) {
				found = true
				break
			}
		}
		if found {
			continue
		}
		key := strings.Join(words, " ")
		if seen[key] {
			continue
		}
		seen[key] = true
		gaps = append(gaps, key)
		if len(gaps) == 4 {
			break
		}
	}
	return gaps
}

var (
	forgotNumRe     = regexp.MustCompile(`^[0-9]+[.)]\s`)
	forgotWordRe    = regexp.MustCompile(`[A-Za-z][A-Za-z0-9_+-]{3,}`)
	forgotAcronymRe = regexp.MustCompile(`\b[A-Z]{2,5}\b`)
	forgotNoiseEn   = map[string]bool{
		"with": true, "from": true, "this": true, "that": true, "your": true, "into": true,
		"when": true, "then": true, "they": true, "them": true, "have": true, "will": true,
		"also": true, "only": true, "more": true, "than": true, "each": true, "some": true,
		"such": true, "like": true, "used": true, "using": true, "about": true, "which": true,
		"what": true, "their": true, "there": true, "these": true, "those": true, "make": true,
		"made": true, "must": true, "should": true, "every": true, "after": true, "before": true,
	}
)

// forgotIdeaWords keeps the words a code file would have to spell if the feature were
// built: latin words of 4+ letters, lowercased, without the English filler.
func forgotIdeaWords(s string) []string {
	var out []string
	seen := map[string]bool{}
	// a short all-caps word is a name the code has to spell too: PDF, API, UI, QR
	for _, w := range forgotAcronymRe.FindAllString(s, -1) {
		w = strings.ToLower(w)
		if seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	for _, w := range forgotWordRe.FindAllString(s, -1) {
		w = strings.ToLower(w)
		if forgotNoiseEn[w] || seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	return out
}
