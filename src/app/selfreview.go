package app

// Stream 4, item 23: the program reads its own code (or a project's code) and
// writes improvement proposals for Mo to accept or reject.
//
// Everything here is deterministic static analysis: no model is called and no
// key is used. It only proposes. A decision is recorded in data/selfreview.json
// and in the decision log, and the code is never edited from this file. Applying
// a change stays a normal edit that Mo approves.

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const selfReviewMethod = "تحليل ساكن محلي (قواعد ثابتة على الكود). مفيش موديل ومفيش مفتاح، والبرنامج مابيعدلش كود لوحده."

const (
	selfReviewMaxFiles = 200
	selfReviewMaxBytes = 1 << 20
	selfReviewMaxOut   = 120
)

var selfCodeExt = map[string]bool{
	".go": true, ".js": true, ".jsx": true, ".ts": true, ".tsx": true,
	".py": true, ".rs": true, ".java": true, ".cs": true,
}

type selfProposal struct {
	ID       string `json:"id"`
	Rule     string `json:"rule"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Evidence string `json:"evidence"`
	Proposal string `json:"proposal"`
	Gain     string `json:"gain"`
	Impact   string `json:"impact"`
	Status   string `json:"status"`
	Decided  string `json:"decided_at,omitempty"`
	Note     string `json:"note,omitempty"`
}

type selfDecision struct {
	Status string `json:"status"`
	At     string `json:"at"`
	Note   string `json:"note,omitempty"`
}

type selfReviewStore struct {
	Decisions map[string]selfDecision `json:"decisions"`
	LastRun   string                  `json:"last_run,omitempty"`
	Target    string                  `json:"target,omitempty"`
}

type selfReviewResponse struct {
	Target    string         `json:"target"`
	Dir       string         `json:"dir"`
	How       string         `json:"dir_from,omitempty"`
	Files     int            `json:"files_reviewed"`
	Proposals []selfProposal `json:"proposals"`
	Counts    map[string]int `json:"counts"`
	Method    string         `json:"method"`
	Note      string         `json:"note,omitempty"`
}

func (g *Gateway) selfReviewPath() string { return filepath.Join(g.P.Data(), "selfreview.json") }

func (g *Gateway) loadSelfReview() selfReviewStore {
	var s selfReviewStore
	if err := readJSON(g.selfReviewPath(), &s); err != nil || s.Decisions == nil {
		s.Decisions = map[string]selfDecision{}
	}
	return s
}

func selfSev(rule string) string {
	switch rule {
	case "hardcoded_secret", "empty_error_block":
		return "high"
	case "panic_in_code", "long_function", "missing_test", "duplicate_block", "route_no_method":
		return "medium"
	}
	return "low"
}

// selfID is stable across edits elsewhere in the file: it hashes the rule, the
// path and the evidence text, not the line number, so a decision survives when
// lines move.
func selfID(rule, path, evidence string) string {
	h := sha256.Sum256([]byte(rule + "|" + path + "|" + strings.Join(strings.Fields(evidence), " ")))
	return hex.EncodeToString(h[:])[:16]
}

// selfGainImpact answers the two questions Mo asked for before anything is
// decided: what gets better if this is applied, and what else is touched. The
// program never applies a change itself; it explains and stops.
func selfGainImpact(rule, path string) (string, string) {
	switch rule {
	case "hardcoded_secret":
		return "المفتاح بيخرج من الكود، فلو الملف اتنشر أو اتشارك مفيش سر بيتكشف", "الملف " + path + " والمكان اللي المفتاح بيتقرا منه، ولازم المفتاح يتغير بعد النقل"
	case "todo_marker":
		return "الشغل المؤجل بيبان في الخطة بدل ما ينسى", "تعليق واحد في " + path + "، ومفيش سلوك بيتغير"
	case "long_line":
		return "السطر بيبقى مقروء ومراجعه أسهل", "تنسيق في " + path + " بس، المنطق زي ما هو"
	case "long_function":
		return "الدالة بتتقسم لقطع صغيرة كل واحدة ليها اسم، فالتست والمراجعة أسهل", "الدالة في " + path + " واللي بينادي عليها، والسلوك لازم يفضل نفسه"
	case "deep_nesting":
		return "الفروع بتبقى أفقية والقراءة أسرع", "الفروع في " + path + "، ومفيش تغيير في النتيجة"
	case "panic_in_code":
		return "البرنامج بيرجع خطأ بدل ما يقفل كله", "مسار الخطأ في " + path + " واللي بينادي عليه"
	case "empty_error_block":
		return "الخطأ بيتسجل أو بيترجع بدل ما يختفي", "مسار الخطأ في " + path + "، وأي حد بيعتمد على إنه صامت"
	case "route_no_method":
		return "المسار بيرد 405 على النوع الغلط بدل ما ينفذ", "هاندلر المسار في " + path + " وكل عميل بينادي عليه"
	case "missing_test":
		return "أي تعديل بعد كده بيبان لو كسر الملف ده", "بيتضاف ملف اختبار جديد جنب " + path + "، والكود نفسه مش بيتغير"
	case "duplicate_block":
		return "الكود المتكرر بيتجمع في مكان واحد، فأي تعديل بيحصل مرة", "المواضع المتكررة في " + path + " واللي بيستخدمها"
	}
	return "الكود بيبقى أوضح والمراجعة أسهل", "الملف " + path + " بس"
}

func selfPropose(rule, path string, line int, title, evidence, proposal string) selfProposal {
	gain, impact := selfGainImpact(rule, path)
	return selfProposal{
		ID: selfID(rule, path, evidence), Rule: rule, Severity: selfSev(rule), Title: title,
		Path: path, Line: line, Evidence: trunc(strings.TrimSpace(evidence), 300), Proposal: proposal,
		Gain: gain, Impact: impact,
	}
}

var (
	selfSecretRe = regexp.MustCompile(`(?i)(api[_-]?key|secret|token|passwd|password|pwd|access[_-]?key)[a-z_]*\s*[:=]\s*["']([^"']{12,})["']`)
	selfKeyRe    = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{16,}`)
	selfTodoRe   = regexp.MustCompile(`(?i)\b(TODO|FIXME|HACK|XXX)\b`)
	selfPanicRe  = regexp.MustCompile(`\bpanic\(`)
	selfFuncRe   = regexp.MustCompile(`^func\s+(?:\([^)]*\)\s*)?[A-Za-z_]\w*`)
	selfErrIfRe  = regexp.MustCompile(`^\s*if\s+err\s*!=\s*nil\s*\{\s*$`)
)

// selfReviewDir walks one directory and returns proposals plus the file count.
func (g *Gateway) selfReviewDir(target, dir string) ([]selfProposal, int, error) {
	type srcFile struct {
		rel  string
		abs  string
		text string
		ext  string
	}
	var files []srcFile
	byDir := map[string]map[string]bool{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, werr error) error {
		if d != nil && scLinkType(d.Type()) { // never read through a symlink or junction
			return nil
		}
		if werr != nil {
			return nil
		}
		if d.IsDir() {
			if skipDirs[d.Name()] && p != dir {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		dd := filepath.ToSlash(filepath.Dir(rel))
		if byDir[dd] == nil {
			byDir[dd] = map[string]bool{}
		}
		byDir[dd][d.Name()] = true
		if len(files) >= selfReviewMaxFiles {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if !selfCodeExt[ext] {
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil || len(b) > selfReviewMaxBytes || strings.IndexByte(string(b[:min(len(b), 4096)]), 0) >= 0 {
			return nil
		}
		files = append(files, srcFile{rel: rel, abs: p, text: string(b), ext: ext})
		return nil
	})
	if err != nil {
		return nil, 0, err
	}

	var out []selfProposal
	for _, f := range files {
		lines := strings.Split(f.text, "\n")
		isTest := strings.Contains(f.rel, "_test.") || strings.Contains(f.rel, ".test.") || strings.Contains(f.rel, ".spec.") || strings.HasPrefix(filepath.Base(f.rel), "test_")

		for i, l := range lines {
			if selfTodoRe.MatchString(l) {
				out = append(out, selfPropose("todo_marker", f.rel, i+1, "علامة شغل مؤجل سايبة في الكود", l,
					"في سطر فيه "+strings.ToUpper(selfTodoRe.FindString(l))+". يا إما اتعمل، يا إما يتحول لبند في الخطة وده يتشال. الاقتراح: اقفل النقطة أو سجلها في خطة المشروع بدل ما تفضل معلقة في الكود."))
			}
			if m := selfSecretRe.FindStringSubmatch(l); m != nil {
				p := selfPropose("hardcoded_secret", f.rel, i+1, "مفتاح أو كلمة سر مكتوبة جوه الكود",
					m[1]+" = \"••••\" ("+strconv.Itoa(len(m[2]))+" حرف)", // never the value itself
					"القيمة دي مكتوبة في الكود، وأي حد يشوف الملف هيشوفها. الاقتراح: تتنقل لإعدادات أو متغير بيئة، والكود يقراها من هناك. البرنامج مابيسجلش القيمة دي في أي مكان.")
				p.ID = selfID(p.Rule, p.Path, p.Evidence+"|"+m[2]) // two different secrets in one file must be two findings; the value is hashed, never shown
				out = append(out, selfInTest(p, isTest))
			}
			if m := selfKeyRe.FindString(l); m != "" {
				p := selfPropose("hardcoded_secret", f.rel, i+1, "مفتاح شكله مفتاح API جوه الكود",
					"sk-•••• ("+strconv.Itoa(len(m))+" حرف)",
					"ده شكل مفتاح API حقيقي. الاقتراح: يتشال من الكود خالص ويتقرا من الإعدادات. لو المفتاح ده كان شغال، الأفضل يتغير من عند المزود.")
				p.ID = selfID(p.Rule, p.Path, p.Evidence+"|"+m)
				out = append(out, selfInTest(p, isTest))
			}
			if len([]rune(l)) > 240 {
				out = append(out, selfPropose("long_line", f.rel, i+1, "سطر طويل قوي", l[:min(len(l), 80)]+"...",
					"السطر طوله "+strconv.Itoa(len([]rune(l)))+" حرف. الاقتراح: يتقسم على أكتر من سطر عشان يبقى مقروء."))
			}
		}

		if f.ext == ".go" && !isTest {
			out = append(out, g.selfGoChecks(f.rel, lines)...)
		}
		if (f.ext == ".js" || f.ext == ".ts" || f.ext == ".jsx" || f.ext == ".tsx") && !isTest {
			out = append(out, selfJSFile(f.rel, f.text)...)
		}
		if f.ext == ".py" && !isTest {
			out = append(out, selfPyFile(f.rel, f.text)...)
		}
		if !isTest && f.ext != ".md" {
			if p := selfMissingTest(f.rel, f.ext, byDir); p != nil {
				out = append(out, *p)
			}
		}
		out = append(out, selfDupBlocks(f.rel, lines)...)
	}

	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := sevRank(out[i].Severity), sevRank(out[j].Severity)
		if ri != rj {
			return ri < rj
		}
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Line < out[j].Line
	})
	if len(out) > selfReviewMaxOut {
		out = out[:selfReviewMaxOut]
	}
	return out, len(files), nil
}

// selfInTest: a key that looks real inside a test file is usually a fake one, so
// it is reported quietly and the proposal says so.
func selfInTest(p selfProposal, isTest bool) selfProposal {
	if !isTest {
		return p
	}
	p.Severity = "low"
	p.Proposal += " الملف ده اختبار، فغالباً المفتاح وهمي؛ لو كده ارفض الاقتراح."
	return p
}

func sevRank(s string) int {
	switch s {
	case "high":
		return 0
	case "medium":
		return 1
	}
	return 2
}

// selfGoChecks: Go-specific rules, each one read straight off the source lines.
func (g *Gateway) selfGoChecks(rel string, lines []string) []selfProposal {
	var out []selfProposal
	const longFunc = 120
	for i := 0; i < len(lines); i++ {
		if !selfFuncRe.MatchString(lines[i]) {
			continue
		}
		depth := 0
		end := i
		opened := false
		for j := i; j < len(lines); j++ {
			depth += strings.Count(lines[j], "{") - strings.Count(lines[j], "}")
			if strings.Contains(lines[j], "{") {
				opened = true
			}
			if opened && depth <= 0 {
				end = j
				break
			}
			end = j
		}
		name := strings.TrimSpace(lines[i])
		if end-i+1 > longFunc {
			out = append(out, selfPropose("long_function", rel, i+1, "دالة طويلة (أكتر من "+strconv.Itoa(longFunc)+" سطر)",
				trunc(name, 90),
				"الدالة دي طولها "+strconv.Itoa(end-i+1)+" سطر. الاقتراح: تتقسم لدوال صغيرة كل واحدة بتعمل حاجة واحدة، وده بيسهل اختبارها."))
		}
		for j := i; j <= end && j < len(lines); j++ {
			if n := len(lines[j]) - len(strings.TrimLeft(lines[j], "\t")); n >= 5 && strings.TrimSpace(lines[j]) != "" && strings.HasPrefix(strings.TrimSpace(lines[j]), "for ") {
				out = append(out, selfPropose("deep_nesting", rel, j+1, "تعشيش عميق جوه الدالة", lines[j],
					"السطر ده جوه خمس مستويات تعشيش أو أكتر. الاقتراح: خروج مبكر (early return) أو دالة مساعدة، عشان القراءة تبقى أسهل."))
				break
			}
		}
	}
	for i, l := range lines {
		if selfPanicRe.MatchString(l) && !strings.HasPrefix(strings.TrimSpace(l), "//") {
			out = append(out, selfPropose("panic_in_code", rel, i+1, "panic بيوقف البرنامج كله", l,
				"panic في برنامج بيخدم طلبات معناه طلب واحد غلط ممكن يوقف كل حاجة. الاقتراح: ترجّع error وتتعامل معاها فوق."))
		}
		if selfErrIfRe.MatchString(l) {
			empty := true
			for j := i + 1; j < len(lines) && j < i+6; j++ {
				t := strings.TrimSpace(lines[j])
				if t == "" || strings.HasPrefix(t, "//") {
					continue
				}
				if t == "}" {
					break
				}
				empty = false
				break
			}
			if empty {
				out = append(out, selfPropose("empty_error_block", rel, i+1, "خطأ بيتشال من غير أي تعامل", l+"  }",
					"في فحص لخطأ والجسم بتاعه فاضي. ده بيخلي المشكلة تختفي من غير ما حد يعرف. الاقتراح: تسجيل الخطأ أو رجوعه للطالب."))
			}
		}
	}
	if strings.Contains(strings.Join(lines, "\n"), "HandleFunc(") && !strings.Contains(strings.Join(lines, "\n"), "r.Method") {
		out = append(out, selfPropose("route_no_method", rel, 1, "مسارات من غير فحص لنوع الطلب",
			"الملف فيه HandleFunc ومفيهوش أي فحص لـ r.Method",
			"المسار بيقبل أي نوع طلب. الاقتراح: فحص r.Method في أول الهاندلر ورد 405 لو النوع مش مسموح."))
	}
	return out
}

func selfJSFile(rel, text string) []selfProposal {
	var out []selfProposal
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "catch") && strings.Contains(t, "{") && strings.Contains(t, "}") && !strings.Contains(t, "console") && !strings.Contains(t, "throw") {
			out = append(out, selfPropose("empty_error_block", rel, i+1, "catch فاضي بيبلع الخطأ", l,
				"الخطأ بيتلقط ومحدش بيعرف بيه. الاقتراح: سجل الخطأ أو رجّعه، أو على الأقل اكتب سبب إنك بتتجاهله."))
		}
	}
	return out
}

func selfPyFile(rel, text string) []selfProposal {
	var out []selfProposal
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if t == "except:" || t == "except Exception:" {
			next := ""
			if i+1 < len(lines) {
				next = strings.TrimSpace(lines[i+1])
			}
			if next == "pass" || next == "" {
				out = append(out, selfPropose("empty_error_block", rel, i+1, "except بيبلع الخطأ", l+" / "+next,
					"الخطأ بيتلقط وبيتجاهل. الاقتراح: تسجيل الخطأ أو رجوعه، ولو المقصود التجاهل اكتب السبب في تعليق."))
			}
		}
	}
	return out
}

// selfMissingTest: a source file with no test file next to it.
func selfMissingTest(rel, ext string, byDir map[string]map[string]bool) *selfProposal {
	dir := filepath.ToSlash(filepath.Dir(rel))
	base := strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel))
	files := byDir[dir]
	if files == nil {
		return nil
	}
	var want []string
	switch ext {
	case ".go":
		for name := range files {
			if strings.HasSuffix(name, "_test.go") {
				return nil // the package has its test file; Go tests are per package, not per file
			}
		}
		want = []string{base + "_test.go"}
	case ".js", ".jsx", ".ts", ".tsx":
		want = []string{base + ".test" + ext, base + ".spec" + ext, base + "Test" + ext}
	case ".py":
		want = []string{"test_" + base + ".py", base + "_test.py"}
	default:
		return nil
	}
	for _, w := range want {
		if files[w] {
			return nil
		}
	}
	gain, impact := selfGainImpact("missing_test", rel)
	return &selfProposal{
		ID: selfID("missing_test", rel, rel), Rule: "missing_test", Severity: selfSev("missing_test"),
		Title: "ملف من غير اختبار", Path: rel, Line: 1, Evidence: "مفيش " + strings.Join(want, " ولا "),
		Proposal: "الملف ده مفيهوش اختبار جنبه. الاقتراح: اختبار حقيقي يغطي أهم حالة فيه، عشان أي تعديل بعد كده يبان لو كسر حاجة.",
		Gain:     gain, Impact: impact,
	}
}

// selfDupBlocks: the same block of code pasted twice in one file.
func selfDupBlocks(rel string, lines []string) []selfProposal {
	const block = 8
	if len(lines) < block*2 {
		return nil
	}
	norm := make([]string, len(lines))
	for i, l := range lines {
		norm[i] = strings.Join(strings.Fields(l), " ")
	}
	trivial := func(s string) bool {
		return s == "" || s == "}" || s == "{" || s == ")" || s == "});" || strings.HasPrefix(s, "//")
	}
	seen := map[string]int{}
	var out []selfProposal
	reported := 0
	for i := 0; i+block <= len(lines); i++ {
		parts := norm[i : i+block]
		body := 0
		for _, p := range parts {
			if !trivial(p) {
				body++
			}
		}
		if body < 6 {
			continue
		}
		key := strings.Join(parts, "\n")
		prev, ok := seen[key]
		if !ok {
			seen[key] = i
			continue
		}
		if i-prev <= block || reported >= 2 {
			continue
		}
		reported++
		out = append(out, selfPropose("duplicate_block", rel, i+1, "نفس الكود متكرر في الملف",
			parts[0]+" ... "+parts[block-1],
			"البلوك ده متكرر في السطر "+strconv.Itoa(prev+1)+" والسطر "+strconv.Itoa(i+1)+". الاقتراح: يتحول لدالة واحدة تتنادى من الاتنين، عشان الإصلاح يحصل في مكان واحد."))
	}
	return out
}

func hasGoSource(dir string) bool {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		n := e.Name()
		if strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") && n != "_testmain.go" {
			return true
		}
	}
	return false
}

// selfSourceDir finds where the program's own source sits in this install, and
// says how it found it. An empty dir means the source is not shipped with this
// build, and the caller reports that honestly instead of guessing.
func (g *Gateway) selfSourceDir() (string, string) {
	type cand struct{ dir, how string }
	var cs []cand
	if v := os.Getenv("COMPANYAPP_SRC"); v != "" {
		cs = append(cs, cand{v, "المتغير COMPANYAPP_SRC"})
	}
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		cs = append(cs, cand{d, "مجلد التشغيل"}, cand{filepath.Join(d, "app"), "مجلد app جنب التشغيل"})
	}
	if wd, err := os.Getwd(); err == nil {
		cs = append(cs, cand{wd, "المجلد الحالي"}, cand{filepath.Join(wd, "app"), "مجلد app في المجلد الحالي"})
	}
	cs = append(cs, cand{g.P.Root, "مجلد البرنامج"}, cand{filepath.Join(g.P.Root, "app"), "مجلد app جوه مجلد البرنامج"})
	for _, c := range cs {
		if c.dir != "" && hasGoSource(c.dir) {
			return c.dir, c.how
		}
	}
	return "", ""
}

// selfReviewRun builds the list for one target and merges the stored decisions.
func (g *Gateway) selfReviewRun(target, dir string) ([]selfProposal, int, error) {
	props, files, err := g.selfReviewDir(target, dir)
	if err != nil {
		return nil, 0, err
	}
	st := g.loadSelfReview()
	for i := range props {
		if d, ok := st.Decisions[props[i].ID]; ok {
			props[i].Status, props[i].Decided, props[i].Note = d.Status, d.At, d.Note
		} else {
			props[i].Status = "pending"
		}
	}
	return props, files, nil
}

// handleSelfReview: GET /api/selfreview?project=NAME&status=pending|all&severity=high
// With no project it reviews the program's own source.
func (g *Gateway) handleSelfReview(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	target, dir, how, note := "self", "", "", ""
	if p := q.Get("project"); p != "" {
		if !g.okProject(w, p) {
			return
		}
		target, dir, how = "project:"+p, g.projectDir(p), "مجلد المشروع"
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			writeErr(w, 404, "المشروع مش موجود")
			return
		}
	} else {
		dir, how = g.selfSourceDir()
		if dir == "" {
			out := selfReviewResponse{
				Target: "self", Files: 0, Proposals: []selfProposal{}, Counts: map[string]int{},
				Method: selfReviewMethod,
				Note:   "مصدر البرنامج مش موجود في النسخة دي، فمش هقدر أراجع كود البرنامج نفسه. حدد مشروع بالاسم عشان أراجع كود المشروع.",
			}
			jsonOut(w, out)
			return
		}
	}
	props, files, err := g.selfReviewRun(target, dir)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	wantStatus := q.Get("status")
	if wantStatus == "" {
		wantStatus = "pending" // the list Mo sees is the one still waiting for him
	}
	wantSev := q.Get("severity")
	kept := []selfProposal{}
	counts := map[string]int{"high": 0, "medium": 0, "low": 0, "pending": 0, "approved": 0, "rejected": 0}
	for _, p := range props {
		counts[p.Severity]++
		counts[p.Status]++
		if wantStatus != "" && wantStatus != "all" && p.Status != wantStatus {
			continue
		}
		if wantSev != "" && p.Severity != wantSev {
			continue
		}
		kept = append(kept, p)
	}
	out := selfReviewResponse{Target: target, Dir: dir, How: how, Files: files, Proposals: kept, Counts: counts, Method: selfReviewMethod, Note: note}
	if len(kept) == 0 {
		out.Note = "مفيش اقتراحات مطابقة. ده مش معناه إن الكود مثالي، معناه إن القواعد الحالية ملقيتش حاجة."
	}
	jsonOut(w, out)
}

var selfIDRe = regexp.MustCompile(`^[a-f0-9]{16}$`)

// handleSelfReviewDecide: POST /api/selfreview/decide {"id":"...","action":"approve|reject|reset","note":"..."}
// It records Mo's decision. It never edits code.
func (g *Gateway) handleSelfReviewDecide(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID     string `json:"id"`
		Action string `json:"action"`
		Note   string `json:"note"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	if !selfIDRe.MatchString(in.ID) {
		writeErr(w, 400, "رقم الاقتراح مش سليم")
		return
	}
	action := strings.ToLower(strings.TrimSpace(in.Action))
	switch action {
	case "approve", "reject", "reset":
	default:
		writeErr(w, 400, "الإجراء لازم يكون approve أو reject أو reset")
		return
	}
	st := g.loadSelfReview()
	now := g.now().Format("2006-01-02 15:04:05")
	status := map[string]string{"approve": "approved", "reject": "rejected", "reset": "pending"}[action]
	if action == "reset" {
		delete(st.Decisions, in.ID)
	} else {
		st.Decisions[in.ID] = selfDecision{Status: status, At: now, Note: trunc(in.Note, 200)}
	}
	st.LastRun, st.Target = now, "decide:"+in.ID
	if err := writeJSON(g.selfReviewPath(), st); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	reason := "قرار على اقتراح مراجعة"
	if in.Note != "" {
		reason += ": " + trunc(in.Note, 120)
	}
	g.logDecision("review", "الاقتراح "+in.ID+" بقى "+status, reason)
	jsonOut(w, map[string]any{
		"id": in.ID, "status": status, "applied": false,
		"note": "القرار اتسجل بس. البرنامج مابيعدلش الكود لوحده؛ التعديل بيتم من صفحة التعديل لما توافق على النص.",
	})
}

// handleSelfReviewHistory: GET /api/selfreview/history
func (g *Gateway) handleSelfReviewHistory(w http.ResponseWriter, r *http.Request) {
	st := g.loadSelfReview()
	type row struct {
		ID string `json:"id"`
		selfDecision
	}
	rows := []row{}
	for id, d := range st.Decisions {
		rows = append(rows, row{ID: id, selfDecision: d})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].At > rows[j].At })
	jsonOut(w, map[string]any{"items": rows, "count": len(rows)})
}

func (g *Gateway) registerSelfReview(mux *http.ServeMux) {
	g.regAPI(mux, "/api/selfreview", g.handleSelfReview)
	g.regAPI(mux, "/api/selfreview/decide", g.handleSelfReviewDecide)
	g.regAPI(mux, "/api/selfreview/history", g.handleSelfReviewHistory)
}
