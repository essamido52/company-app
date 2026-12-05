package app

// 46, the part Mo asked for on 5 December: the company should speak up while it is replying,
// inside the chat itself, and name what the owner forgot or missed, the result so far, a new
// idea, and something that could be swapped for something better.
//
// Every hint carries a trace: a file the hint was read from, or the owner's own words. No
// model call and no invented hint: when nothing real is found, nothing is said. That is the
// rule from item 45 and 90 applied here, a claim without a trace is not allowed.

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type chatHint struct {
	Kind  string `json:"kind"` // forgot | result | idea | swap
	Text  string `json:"text"`
	Trace string `json:"trace"`
}

// swapTable is what "ممكن نبدل دي بأحسن" is allowed to say: only for a dependency the project
// really declares, and only where the replacement is a fact about the platform, not taste.
var swapTable = []struct{ Dep, Better, Why string }{
	{"github.com/gorilla/mux", "net/http.ServeMux", "الراوتر موجود جوه Go نفسه من غير مكتبة"},
	{"github.com/sirupsen/logrus", "log/slog", "اللوج بقى جوه Go من 1.21"},
	{"moment", "Intl.DateTimeFormat", "تنسيق التواريخ موجود في المتصفح نفسه"},
	{"lodash", "دوال JavaScript الأصلية", "معظم اللي في lodash بقى في اللغة"},
	{"axios", "fetch", "fetch موجود في المتصفح وفي Node"},
}

var chatPromiseRe = regexp.MustCompile(`(هبعت|هبعتلك|هعمل|هجهز|هجيب|بكرة|الأسبوع الجاي|لحد|الموعد|فاتورة|ميزانية|عقد)`)

func clipText(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}

// projectCodeText is the code of the project as one string, plus how many files it came from.
func projectCodeText(dir string) (string, int) {
	var b strings.Builder
	n := 0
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
		switch strings.ToLower(filepath.Ext(d.Name())) {
		case ".go", ".js", ".ts", ".tsx", ".jsx", ".py", ".rs", ".java", ".rb", ".php", ".cs":
		default:
			return nil
		}
		if fi, e := d.Info(); e == nil && fi.Size() > 400<<10 {
			return nil
		}
		if c, e := os.ReadFile(p); e == nil {
			b.Write(c)
			b.WriteByte('\n')
			n++
		}
		return nil
	})
	return b.String(), n
}

// declaredDeps is every dependency the project's own dependency files name.
func declaredDeps(dir string) map[string]string {
	out := map[string]string{}
	for _, f := range []string{"go.mod", "package.json", "requirements.txt"} {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			out[strings.TrimSpace(line)] = f
		}
	}
	return out
}

// chatHints builds what the company says next to its reply. dir may not exist yet (a fresh
// project), and then only the owner's own words can produce a hint.
func chatHints(dir, userText, reply string) []chatHint {
	var out []chatHint
	add := func(kind, text, trace string) {
		if len(out) < 5 {
			out = append(out, chatHint{kind, text, trace})
		}
	}

	// 1) the owner said he would do something and the reply never came back to it.
	seen := map[string]bool{}
	for _, w := range chatPromiseRe.FindAllString(userText, -1) {
		if seen[w] || strings.Contains(reply, w) {
			continue
		}
		seen[w] = true
		add("forgot", "انت قلت «"+w+"» والرد ما رجعش ليها. خلّيها في دماغك.", "كلامك: "+clipText(userText, 60))
	}

	// 2) what the project files themselves show is missing.
	if _, err := os.Stat(dir); err == nil {
		items := forgottenInProject(dir)
		shown := 0
		for _, it := range items {
			if it.ID == "idea" {
				continue // said below with its own wording
			}
			add("forgot", it.Title+": "+it.Why, "من ملفات المشروع")
			shown++
			if shown == 2 {
				break
			}
		}
		code, files := projectCodeText(dir)
		// 3) a new idea: something the project wrote about itself that the code never got.
		if gaps := forgotIdeaGaps(dir, code); len(gaps) > 0 {
			add("idea", "فكرة مكتوبة ومش منفّذة: "+gaps[0], "README/SPEC مقابل الكود")
		}
		// 4) swap: only for a dependency that is really declared.
		deps := declaredDeps(dir)
		for _, s := range swapTable {
			file := ""
			for line, f := range deps {
				if strings.Contains(line, s.Dep) {
					file = f
					break
				}
			}
			if file == "" {
				continue
			}
			add("swap", "ممكن نبدل "+s.Dep+" بـ"+s.Better+": "+s.Why, file)
			break
		}
		// 5) the result so far, measured from the files, not estimated.
		if files > 0 {
			add("result", "النتيجة لحد دلوقتي: "+itoa(files)+" ملف كود في المشروع", "عدّ الملفات في مجلد المشروع")
		}
	}
	if out == nil {
		out = []chatHint{}
	}
	return out
}
