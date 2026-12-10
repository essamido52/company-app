package app

// Stream F1: patterns. A native rule engine inspired by semgrep. It scans Go and
// Python files for SQL injection, unsafe exec, unsafe input handling and hardcoded
// secrets. If semgrep is installed AND the owner put a rules file at
// config/semgrep-rules.yml, it also runs semgrep (metrics off, local rules only).

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type patRule struct {
	ID, Lang, Severity, Msg, Fix string
	Re                           *regexp.Regexp
}

type PatFinding struct {
	Rule     string `json:"rule"`
	Severity string `json:"severity"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Text     string `json:"text"`
	Msg      string `json:"msg"`
	Fix      string `json:"fix"`
}

type PatReport struct {
	Project  string       `json:"project,omitempty"`
	Files    int          `json:"files"`
	Findings []PatFinding `json:"findings"`
	Notes    []string     `json:"notes"`
	Engine   string       `json:"engine"`
}

func pr(id, lang, sev, re, msg, fix string) patRule {
	return patRule{ID: id, Lang: lang, Severity: sev, Re: regexp.MustCompile(re), Msg: msg, Fix: fix}
}

var patRules = []patRule{
	pr("go-sql-concat", "go", "high", `\.(Query|QueryRow|Exec)(Context)?\(.*(\+\s*\w|fmt\.Sprintf)`, "SQL بيتبني بدمج نصوص (SQL injection)", "استخدم placeholders زي ? أو $1 ومرر القيم كـ args"),
	pr("go-exec-shell", "go", "high", `exec\.Command(Context)?\(\s*(\w+,\s*)?"(sh|bash|cmd|cmd\.exe|powershell)"\s*,\s*"(-c|/c|-Command)"`, "تشغيل أمر عن طريق shell (exec غير آمن)", "نادي البرنامج مباشرة مع args منفصلة من غير shell"),
	pr("go-exec-var", "go", "medium", `exec\.Command(Context)?\(\s*(\w+,\s*)?[a-z]\w*(\.\w+)*\s*[,)]`, "اسم البرنامج جاي من متغير، اتأكد إنه مش من مدخل المستخدم", "قارن الاسم بقائمة مسموحة قبل التشغيل"),
	pr("go-tls-skip", "go", "high", `InsecureSkipVerify:\s*true`, "تعطيل فحص شهادة TLS", "شيل الخيار واستخدم شهادة صحيحة"),
	pr("go-weak-hash", "go", "medium", `\b(md5|sha1)\.(New|Sum)\(`, "hash ضعيف (md5 أو sha1)", "استخدم sha256 أو أقوى (وbcrypt/argon2 للباسورد)"),
	pr("go-path-input", "go", "high", `filepath\.Join\(.*(r\.URL\.Query\(\)|r\.FormValue|r\.PathValue)`, "مسار ملف مبني من مدخل المستخدم (path traversal)", "نضّف المسار وتأكد إنه جوه فولدر مسموح"),
	pr("go-http-serve-root", "go", "medium", `http\.Dir\(\s*"(/|\.|\.\.)"\s*\)`, "بتقدم فولدر واسع جدًا على HTTP", "حدد فولدر static معين"),
	pr("go-secret", "go", "high", `(?i)\b(password|passwd|secret|api_?key|token)\w*\s*(:=|=|:)\s*"[^"\s]{8,}"`, "سر مكتوب في الكود", "حطه في env أو الـ vault"),
	pr("py-sql-format", "py", "high", `\.execute(many)?\(\s*(f["']|["'][^"']*["']\s*(%|\.format\(|\+))`, "SQL بيتبني بـ format أو دمج (SQL injection)", "استخدم execute(sql, params)"),
	pr("py-os-system", "py", "high", `\bos\.(system|popen)\(`, "تشغيل أمر shell بـ os.system", "استخدم subprocess.run مع list من غير shell=True"),
	pr("py-shell-true", "py", "high", `subprocess\.\w+\(.*shell\s*=\s*True`, "subprocess مع shell=True", "مرر list من args وشيل shell=True"),
	pr("py-eval", "py", "high", `(^|[^\w.])(eval|exec)\(`, "eval أو exec على نص (تنفيذ كود غير آمن)", "استخدم ast.literal_eval أو parser مخصص"),
	pr("py-pickle", "py", "high", `\bpickle\.loads?\(`, "pickle على بيانات غير موثوقة", "استخدم json"),
	pr("py-yaml-load", "py", "medium", `\byaml\.load\(([^)]*)\)`, "yaml.load من غير safe loader", "استخدم yaml.safe_load"),
	pr("py-verify-false", "py", "high", `verify\s*=\s*False`, "تعطيل فحص شهادة TLS", "شيل verify=False"),
	pr("py-secret", "py", "high", `(?i)\b(password|passwd|secret|api_?key|token)\w*\s*=\s*["'][^"'\s]{8,}["']`, "سر مكتوب في الكود", "حطه في env أو الـ vault"),
}

var patFakeVal = regexp.MustCompile(`(?i)(example|dummy|changeme|placeholder|your[_-]|xxxx|fake|sample|test|<[^>]+>|\$\{|%s|todo|redacted|\*\*\*\*)`)

var fSkipDirs = map[string]bool{".git": true, "node_modules": true, "vendor": true, "data": true, "__pycache__": true, ".venv": true, "venv": true, "dist": true, "build": true}

// fWalk lists regular text-sized files under dir (skips vendored and hidden build dirs).
func fWalk(dir string, exts map[string]bool, maxBytes int64) []string {
	var out []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if d != nil && scLinkType(d.Type()) { // never read through a symlink or junction
			return nil
		}
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != dir && fSkipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if exts != nil && !exts[strings.ToLower(filepath.Ext(p))] {
			return nil
		}
		if fi, e := d.Info(); e != nil || !fi.Mode().IsRegular() || fi.Size() > maxBytes {
			return nil
		}
		out = append(out, p)
		return nil
	})
	sort.Strings(out)
	return out
}

func fRel(dir, p string) string {
	r, err := filepath.Rel(dir, p)
	if err != nil {
		return p
	}
	return filepath.ToSlash(r)
}

// patScanLines applies the native rules to one file's lines.
func patScanLines(rel, lang string, lines []string) []PatFinding {
	var out []PatFinding
	for i, ln := range lines {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "//") || strings.HasPrefix(t, "#") || strings.Contains(ln, "nosec") {
			continue
		}
		for _, r := range patRules {
			if r.Lang != lang || !r.Re.MatchString(ln) {
				continue
			}
			if strings.HasSuffix(r.ID, "-secret") && patFakeVal.MatchString(ln) {
				continue
			}
			if r.ID == "py-yaml-load" && strings.Contains(ln, "Loader") {
				continue
			}
			if r.ID == "go-exec-var" && regexp.MustCompile(`exec\.Command(Context)?\(\s*(ctx|context\.\w+)\s*[,)]`).MatchString(ln) && !strings.Contains(ln, ",") {
				continue
			}
			if len(t) > 160 {
				t = t[:160] + "..."
			}
			out = append(out, PatFinding{Rule: r.ID, Severity: r.Severity, File: rel, Line: i + 1, Text: t, Msg: r.Msg, Fix: r.Fix})
		}
	}
	return out
}

func patReadLines(p string) []string {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	var ls []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		ls = append(ls, sc.Text())
	}
	return ls
}

// PatScanDir scans a project folder. Test files are scanned for exec/SQL rules but
// their "secret" hits are dropped (test values).
func PatScanDir(dir string) PatReport {
	rep := PatReport{Engine: "native", Findings: []PatFinding{}, Notes: []string{}}
	files := fWalk(dir, map[string]bool{".go": true, ".py": true}, 2<<20)
	for _, p := range files {
		lang := "go"
		if strings.HasSuffix(p, ".py") {
			lang = "py"
		}
		rel := fRel(dir, p)
		isTest := strings.HasSuffix(p, "_test.go") || strings.Contains(rel, "testdata/") || strings.HasPrefix(filepath.Base(p), "test_")
		fs := patScanLines(rel, lang, patReadLines(p))
		for _, f := range fs {
			if isTest && strings.HasSuffix(f.Rule, "-secret") {
				continue
			}
			rep.Findings = append(rep.Findings, f)
		}
		rep.Files++
	}
	sevOrder := map[string]int{"high": 0, "medium": 1, "low": 2}
	sort.SliceStable(rep.Findings, func(i, j int) bool {
		a, b := rep.Findings[i], rep.Findings[j]
		if sevOrder[a.Severity] != sevOrder[b.Severity] {
			return sevOrder[a.Severity] < sevOrder[b.Severity]
		}
		if a.File != b.File {
			return a.File < b.File
		}
		return a.Line < b.Line
	})
	if rep.Files == 0 {
		rep.Notes = append(rep.Notes, "مفيش ملفات Go أو Python في المشروع لسه، مفيش حاجة تتفحص.")
	}
	// optional semgrep
	rules := filepath.Join(dir, "config", "semgrep-rules.yml")
	if hasFile(dir, filepath.Join("config", "semgrep-rules.yml")) {
		out, _, ok := run(dir, 2*time.Minute, "semgrep", "--metrics=off", "--disable-version-check", "--quiet", "--json", "--config", rules, ".")
		if !ok {
			rep.Notes = append(rep.Notes, "semgrep مش منصب، اشتغلنا بالقواعد native بس (ده طبيعي ومش مشكلة).")
		} else {
			var sg struct {
				Results []struct {
					CheckID string `json:"check_id"`
					Path    string `json:"path"`
					Start   struct {
						Line int `json:"line"`
					} `json:"start"`
					Extra struct {
						Message  string `json:"message"`
						Severity string `json:"severity"`
					} `json:"extra"`
				} `json:"results"`
			}
			if i := strings.Index(out, "{"); i >= 0 && json.Unmarshal([]byte(out[i:]), &sg) == nil {
				rep.Engine = "native+semgrep"
				for _, r := range sg.Results {
					rep.Findings = append(rep.Findings, PatFinding{Rule: "semgrep:" + r.CheckID, Severity: strings.ToLower(r.Extra.Severity), File: r.Path, Line: r.Start.Line, Msg: r.Extra.Message})
				}
			} else {
				rep.Notes = append(rep.Notes, "semgrep اشتغل بس الناتج مش مقروء، اتجاهلناه.")
			}
		}
	} else if _, _, ok := run(dir, 5*time.Second, "semgrep", "--version"); ok {
		rep.Notes = append(rep.Notes, "semgrep منصب. حط قواعدك في config/semgrep-rules.yml عشان يشتغل مع القواعد native.")
	}
	return rep
}

var fProjMu sync.Mutex

// fProject resolves ?project= to an existing folder, with neutral hints (never a red error).
func (g *Gateway) fProject(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	p := r.URL.Query().Get("project")
	if p == "" && r.Method == "POST" {
		p = r.FormValue("project")
	}
	if !validProjectName(p) {
		jsonOut(w, map[string]any{"ok": false, "hint": "اكتب اسم المشروع (عربي أو إنجليزي، أرقام، و- أو _ أو مسافة) عشان نبدأ."})
		return "", "", false
	}
	dir := g.projectDir(p)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		jsonOut(w, map[string]any{"ok": false, "hint": "المشروع " + p + " لسه مش موجود. اعمله الأول وبعدين جرب تاني."})
		return "", "", false
	}
	return p, dir, true
}

func (g *Gateway) registerPatterns(mux *http.ServeMux) {
	mux.HandleFunc("/api/patterns/scan", func(w http.ResponseWriter, r *http.Request) {
		p, dir, ok := g.fProject(w, r)
		if !ok {
			return
		}
		rep := PatScanDir(dir)
		rep.Project = p
		jsonOut(w, map[string]any{"ok": true, "report": rep, "summary": patSummary(rep)})
	})
	mux.HandleFunc("/api/patterns/rules", func(w http.ResponseWriter, r *http.Request) {
		var rs []map[string]string
		for _, x := range patRules {
			rs = append(rs, map[string]string{"id": x.ID, "lang": x.Lang, "severity": x.Severity, "msg": x.Msg})
		}
		jsonOut(w, map[string]any{"ok": true, "rules": rs})
	})
}

func patSummary(r PatReport) string {
	if len(r.Findings) == 0 {
		return "تمام، فحصنا " + itoa(r.Files) + " ملف ومفيش مشاكل واضحة (patterns)."
	}
	return "لقينا " + itoa(len(r.Findings)) + " ملاحظة في " + itoa(r.Files) + " ملف. ابدأ بالـ high."
}

func itoa(n int) string { return fmtInt(n) }
