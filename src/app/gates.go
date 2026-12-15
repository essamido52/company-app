package app

// Phase 5 (first part): real, non-AI check gates and the rules layer.
// A gate returns passed / failed / not applicable. "Not applicable" is never counted as a pass.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type Finding struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Msg  string `json:"msg"`
}

type GateResult struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Applicable bool      `json:"applicable"`
	Passed     bool      `json:"passed"`
	Findings   []Finding `json:"findings,omitempty"`
	Note       string    `json:"note,omitempty"`
	// 187: غير متحقق = مفيش أداة أو مفيش أمر معروف. مش فشل ومش نجاح.
	Unverified bool   `json:"unverified,omitempty"`
	Why        string `json:"why,omitempty"`
}

type srcFile struct {
	Rel, Ext string
	Lines    []string
	IsTest   bool
}

var codeExt = map[string]bool{".go": true, ".py": true, ".js": true, ".jsx": true, ".ts": true, ".tsx": true, ".java": true, ".rs": true, ".cs": true, ".php": true, ".rb": true, ".kt": true, ".swift": true, ".c": true, ".cpp": true, ".h": true, ".html": true, ".css": true, ".sh": true, ".ps1": true}

func isTestPath(rel string) bool {
	l := strings.ToLower(filepath.ToSlash(rel))
	base := filepath.Base(l)
	return strings.Contains(l, "/tests/") || strings.HasPrefix(l, "tests/") || strings.Contains(l, "/__tests__/") || strings.Contains(l, "/test/") ||
		strings.HasSuffix(base, "_test.go") || strings.HasPrefix(base, "test_") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") || strings.HasSuffix(base, "_spec.rb")
}

func loadSources(dir string) ([]srcFile, error) {
	var out []srcFile
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if d != nil && scLinkType(d.Type()) { // never read through a symlink or junction
			return nil
		}
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDirs[d.Name()] && p != dir {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if !codeExt[ext] {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil || len(b) > 2<<20 {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		out = append(out, srcFile{rel, ext, strings.Split(string(b), "\n"), isTestPath(rel)})
		return nil
	})
	return out, err
}

type lineRule struct {
	re       *regexp.Regexp
	msg      string
	skipTest bool
}

func scan(files []srcFile, rules []lineRule) []Finding {
	var f []Finding
	for _, sf := range files {
		for i, l := range sf.Lines {
			for _, r := range rules {
				if r.skipTest && sf.IsTest {
					continue
				}
				if r.re.MatchString(l) {
					f = append(f, Finding{sf.Rel, i + 1, r.msg})
				}
			}
		}
	}
	return f
}

var (
	stubRules = []lineRule{
		{regexp.MustCompile(`(?i)\b(TODO|FIXME|XXX|HACK)\b`), "TODO/FIXME في الكود", false},
		{regexp.MustCompile(`(?i)not\s*implemented|NotImplementedError|unimplemented!?\(|todo!\(`), "دالة غير منفذة", false},
		{regexp.MustCompile(`(?i)panic\(\s*"(todo|not implemented|unimplemented)`), "panic كبديل عن التنفيذ", false},
		{regexp.MustCompile(`^\s*\.\.\.\s*$`), "جسم دالة فاضي (...)", false},
	}
	placeholderRules = []lineRule{
		{regexp.MustCompile(`(?i)lorem ipsum`), "نص lorem ipsum", true},
		{regexp.MustCompile(`(?i)\b(your[_-]?api[_-]?key|your[_-]?token|changeme|replace[_-]?me|insert[_-]?here|placeholder[_-]?value)\b`), "قيمة placeholder", true},
		{regexp.MustCompile(`(?i)\b(foo@bar|test@test\.com|john\.doe|example\.com)\b`), "بيانات وهمية", true},
	}
	mockRules = []lineRule{
		{regexp.MustCompile(`(?i)\b(mock|fake|dummy|stub)(ed|s)?[_ -]?(data|response|user|result|api|service|db|database)\b`), "بيانات مزيفة في الكود الفعلي", true},
		{regexp.MustCompile(`(?i)(hard-?coded|simulat(e|ed|ion))\b.*\b(response|result|data)\b`), "محاكاة أو قيمة ثابتة بدل الحقيقي", true},
	}
	silentRules = []lineRule{
		{regexp.MustCompile(`^\s*except(\s+\w+)?\s*:\s*(pass)?\s*$`), "except فاضي أو bare", false},
		{regexp.MustCompile(`catch\s*(\(\s*\w*\s*\))?\s*\{\s*\}`), "catch فاضي", false},
		{regexp.MustCompile(`^\s*_\s*=\s*err\s*$`), "تجاهل خطأ (_ = err)", false},
		{regexp.MustCompile(`if\s+err\s*!=\s*nil\s*\{\s*\}`), "if err فاضي", false},
	}
	secretRules = []lineRule{
		{regexp.MustCompile(`sk-[A-Za-z0-9_\-]{20,}`), "مفتاح سري في الكود", false},
		{regexp.MustCompile(`nvapi-[A-Za-z0-9_\-]{20,}|gsk_[A-Za-z0-9]{20,}|AIza[0-9A-Za-z_\-]{30,}|ghp_[A-Za-z0-9]{30,}|AKIA[0-9A-Z]{16}`), "مفتاح سري في الكود", false},
		{regexp.MustCompile(`-----BEGIN (RSA |EC |OPENSSH )?PRIVATE KEY-----`), "مفتاح خاص في الكود", false},
		{regexp.MustCompile(`(?i)(password|passwd|secret|api[_-]?key)\s*[:=]\s*["'][^"'\s]{6,}["']`), "كلمة سر مكتوبة في الكود", true},
	}
	emptyFuncRules = []*regexp.Regexp{
		regexp.MustCompile(`func\s+(\([^)]*\)\s*)?\w+\s*\([^)]*\)[^{]*\{\s*\}`),
		regexp.MustCompile(`function\s*\*?\s*\w*\s*\([^)]*\)\s*\{\s*\}`),
	}
)

func simpleGate(id, name string, files []srcFile, rules []lineRule) GateResult {
	if len(files) == 0 {
		return GateResult{ID: id, Name: name, Applicable: false, Note: "مفيش ملفات كود"}
	}
	f := scan(files, rules)
	return GateResult{ID: id, Name: name, Applicable: true, Passed: len(f) == 0, Findings: f}
}

func gateEmptyFuncs(files []srcFile) GateResult {
	var f []Finding
	for _, sf := range files {
		if sf.Ext != ".go" && sf.Ext != ".js" && sf.Ext != ".ts" && sf.Ext != ".jsx" && sf.Ext != ".tsx" {
			continue
		}
		for i, l := range sf.Lines {
			for _, re := range emptyFuncRules {
				if re.MatchString(l) {
					f = append(f, Finding{sf.Rel, i + 1, "دالة جسمها فاضي"})
				}
			}
		}
	}
	// python: def followed only by pass / docstring / ...
	for _, sf := range files {
		if sf.Ext != ".py" {
			continue
		}
		for i, l := range sf.Lines {
			if regexp.MustCompile(`^\s*def\s+\w+\(`).MatchString(l) {
				j := i + 1
				for j < len(sf.Lines) && strings.TrimSpace(sf.Lines[j]) == "" {
					j++
				}
				if j < len(sf.Lines) {
					t := strings.TrimSpace(sf.Lines[j])
					if t == "pass" || t == "..." {
						f = append(f, Finding{sf.Rel, i + 1, "دالة جسمها pass"})
					}
				}
			}
		}
	}
	return GateResult{ID: "empty-funcs", Name: "كشف الدوال الفاضية", Applicable: len(files) > 0, Passed: len(f) == 0, Findings: f}
}

func run(dir string, timeout time.Duration, name string, args ...string) (string, error, bool) {
	bin, ok := toolPath(name) // the program's own copy first, then PATH
	if !ok {
		return "", nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := hiddenCommandContext(ctx, bin, args...)
	hideWindow(cmd)
	cmd.Dir = dir
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	out := buf.String()
	out = utf8clip(out, 4000) // byte budget, never through the middle of a character
	return out, err, true
}

func hasFile(dir, name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }

func countExt(files []srcFile, exts ...string) int {
	n := 0
	for _, f := range files {
		for _, e := range exts {
			if f.Ext == e {
				n++
			}
		}
	}
	return n
}

// gateBuild: syntax / compile per language, with real compilers and interpreters.
func gateBuild(dir string, files []srcFile) GateResult {
	g := GateResult{ID: "build", Name: "بناء الكود وفحص الصياغة", Applicable: false}
	var notes []string
	check := func(label, tool string, out string, err error, ran bool) {
		if !ran {
			// a tool that is not installed is not "not applicable": the code was never
			// built, so the gate fails and names the missing tool. A missing tool can
			// never be counted as a pass.
			g.Applicable = true
			g.Findings = append(g.Findings, Finding{"", 0, label + ": أداة التحقق «" + tool + "» مش منصبة — الكود ماتبناش، ومفيش قبول من غير بناء"})
			return
		}
		g.Applicable = true
		if err != nil {
			g.Findings = append(g.Findings, Finding{"", 0, label + " فشل: " + failText(label, out, err)})
		}
	}
	if hasFile(dir, "go.mod") {
		// z255: البناء بيتكتب في مجلد مؤقت بره المشروع. قبل كده `go build ./...`
		// على مشروع فيه main واحد كان بيسيب ملف تنفيذي جوه مجلد المستخدم بعد كل
		// فحص ناجح.
		// `go build -o <dir>/ ./...` بيرفض مكتبة من غير main («no main packages to
		// build»)، فبنوجّه المخرج للمجلد المؤقت بس لما فيه main فعلًا.
		hasMain := false
		for _, f := range files {
			if f.Ext != ".go" {
				continue
			}
			for i, l := range f.Lines {
				if i > 10 {
					break
				}
				if strings.HasPrefix(strings.TrimSpace(l), "package main") {
					hasMain = true
					break
				}
			}
			if hasMain {
				break
			}
		}
		outDir, terr := os.MkdirTemp("", "zaynox-gate-build-")
		if !hasMain || terr != nil {
			out, err, ran := run(dir, 3*time.Minute, "go", "build", "./...")
			check("go build", "go", out, err, ran)
		} else {
			out, err, ran := run(dir, 3*time.Minute, "go", "build", "-o", outDir+string(os.PathSeparator), "./...")
			_ = os.RemoveAll(outDir)
			check("go build", "go", out, err, ran)
		}
		if terr == nil {
			_ = os.RemoveAll(outDir)
		}
	}
	if countExt(files, ".py") > 0 {
		py := "python3"
		if p, ok := toolAny("python3", "python"); ok {
			py = p
		}
		for _, f := range files {
			if f.Ext == ".py" {
				out, err, ran := run(dir, time.Minute, py, "-m", "py_compile", f.Rel)
				check("python "+f.Rel, "python3", out, err, ran)
				if !ran {
					break
				}
			}
		}
	}
	for _, f := range files {
		if f.Ext == ".js" {
			out, err, ran := run(dir, time.Minute, "node", "--check", f.Rel)
			check("node "+f.Rel, "node", out, err, ran)
			if !ran {
				break
			}
		}
	}
	if hasFile(dir, "tsconfig.json") {
		if hasFile(dir, "node_modules/.bin/tsc") || hasFile(dir, "node_modules/.bin/tsc.cmd") {
			out, err, ran := run(dir, 3*time.Minute, "npx", "--no-install", "tsc", "--noEmit")
			check("tsc", "npx", out, err, ran)
		} else {
			notes = append(notes, "tsc: مفيش node_modules، شغّل التثبيت الأول")
		}
	}
	g.Passed = g.Applicable && len(g.Findings) == 0
	g.Note = strings.Join(notes, "; ")
	return g
}

// gateTests: runs the project's real tests.
func gateTests(dir string, files []srcFile) GateResult {
	g := GateResult{ID: "tests", Name: "تشغيل الاختبارات الفعلية"}
	var notes []string
	if hasFile(dir, "go.mod") && countExt(files, ".go") > 0 {
		hasT := false
		for _, f := range files {
			if f.IsTest && f.Ext == ".go" {
				hasT = true
			}
		}
		if hasT {
			out, err, ran := run(dir, 5*time.Minute, "go", "test", "./...")
			if ran {
				g.Applicable = true
				if err != nil {
					g.Findings = append(g.Findings, Finding{"", 0, "go test فشل: " + failText("go test ./...", out, err)})
				}
			} else {
				g.Applicable = true
				g.Findings = append(g.Findings, Finding{"", 0, "أداة التحقق «go» مش منصبة — الاختبارات ماتشغلتش، ومفيش قبول من غير تشغيلها"})
			}
		} else {
			g.Applicable = true
			g.Findings = append(g.Findings, Finding{"", 0, "مفيش ولا اختبار في المشروع"})
		}
	}
	if hasFile(dir, "pytest.ini") || hasFile(dir, "pyproject.toml") || countExt(files, ".py") > 0 {
		hasT := false
		for _, f := range files {
			if f.IsTest && f.Ext == ".py" {
				hasT = true
			}
		}
		if hasT {
			out, err, ran := run(dir, 5*time.Minute, "python3", "-m", "pytest", "-q")
			if !ran {
				out, err, ran = run(dir, 5*time.Minute, "python", "-m", "pytest", "-q")
			}
			if ran {
				g.Applicable = true
				if err != nil {
					g.Findings = append(g.Findings, Finding{"", 0, "pytest فشل: " + failText("python3 -m pytest -q", out, err)})
				}
			} else {
				g.Applicable = true
				g.Findings = append(g.Findings, Finding{"", 0, "أداة التحقق «python3» (pytest) مش منصبة — الاختبارات ماتشغلتش، ومفيش قبول من غير تشغيلها"})
			}
		} else if countExt(files, ".py") > 0 {
			g.Applicable = true
			g.Findings = append(g.Findings, Finding{"", 0, "مفيش اختبارات Python في المشروع"})
		}
	}
	if hasFile(dir, "package.json") {
		// 186: تستات Node بقت مدعومة بموافقة مو. نفس مسار Go: أمر، كود خروج، أول
		// ١٠ أسطر. ومفيش سكربت test = حقيقة تتقال، مش فشل.
		hasTest, why := nodeTestScript(dir)
		switch {
		case why != "":
			g.Applicable = true
			g.Findings = append(g.Findings, Finding{"", 0, why})
		case hasTest:
			g.Applicable = true
			runNodeTests(&g, dir, &notes)
		}
	}
	// 187: أي نوع مشروع تاني (Rust, Java, .NET, Ruby, PHP, Elixir, Dart, Swift,
	// CMake, Makefile, test.sh) بياخد أوامر البناء من الجدول.
	if r, ok := pickRunner(dir, files); ok && r.Kind != "Go" && r.Kind != "Node" && r.Kind != "Python" {
		runProjectSteps(&g, dir, r.Build, &notes)
	}
	// 187: نفس الجدول لأمر التست، وأي نوع مشروع مش معروف بيبقى غير متحقق
	// (مش فشل ومش نجاح) برسالة صريحة.
	if r, ok := pickRunner(dir, files); ok && r.Kind != "Go" && r.Kind != "Node" && r.Kind != "Python" {
		if steps, why := projectTestSteps(dir, files, r); why != "" {
			g.Applicable = true
			g.Findings = append(g.Findings, Finding{"", 0, why})
		} else if len(steps) > 0 {
			runProjectSteps(&g, dir, steps, &notes)
		}
	}
	if !g.Applicable && !g.Unverified {
		g.Unverified = true
		g.Why = "مش عارف أختبر المشروع ده: مفيش ملف مشروع معروف ولا Makefile ولا test.sh — التست ماحصلش، فالفحص غير متحقق مش ناجح"
		notes = append(notes, g.Why)
	}
	g.Passed = g.Applicable && !g.Unverified && len(g.Findings) == 0
	g.Note = strings.Join(notes, "; ")
	return g
}

// RunGates runs every registered gate on the project directory.
// allGates is the single registry of every gate, in display/run order. GateCount and
// RunGates both read it, so the number the UI shows can never drift from reality.
var allGates = []func(dir string, files, nonTest []srcFile) GateResult{
	func(dir string, files, _ []srcFile) GateResult { return gateBuild(dir, files) },
	func(_ string, _, nonTest []srcFile) GateResult {
		return simpleGate("stubs", "كشف TODO والدوال غير المنفذة", nonTest, stubRules)
	},
	func(_ string, _, nonTest []srcFile) GateResult { return gateEmptyFuncs(nonTest) },
	func(_ string, files, _ []srcFile) GateResult {
		return simpleGate("placeholders", "كشف القيم الثابتة والـ placeholders", files, placeholderRules)
	},
	func(_ string, files, _ []srcFile) GateResult {
		return simpleGate("mocks", "كشف الـ mock والبيانات المزيفة", files, mockRules)
	},
	func(_ string, files, _ []srcFile) GateResult {
		return simpleGate("silent-errors", "كشف الأخطاء الصامتة", files, silentRules)
	},
	func(_ string, files, _ []srcFile) GateResult {
		return simpleGate("secrets", "كشف الأسرار المكشوفة", files, secretRules)
	},
	func(dir string, files, _ []srcFile) GateResult { return gateTests(dir, files) },
	func(_ string, files, _ []srcFile) GateResult { return gateTrivial(files) },
	func(_ string, _, nonTest []srcFile) GateResult { return gateInfiniteLoops(nonTest) },
	func(_ string, _, nonTest []srcFile) GateResult { return gateModuleMix(nonTest) },
	func(dir string, _, nonTest []srcFile) GateResult { return gateImports(dir, nonTest) },
	func(_ string, _, nonTest []srcFile) GateResult { return gateFakeData(nonTest) },
	func(_ string, _, nonTest []srcFile) GateResult { return gateA11y(nonTest) },
	func(dir string, _, nonTest []srcFile) GateResult { return gateDeps(dir, nonTest) },
	func(dir string, files, _ []srcFile) GateResult { return gateCoverage(dir, files) },
	func(dir string, files, _ []srcFile) GateResult { return gateCleanCopy(dir, files) },
	func(dir string, files, _ []srcFile) GateResult { return gateLint(dir, files) },
	func(dir string, files, _ []srcFile) GateResult { return gateBoot(dir, files) },
	func(dir string, files, _ []srcFile) GateResult { return gateVuln(dir, files) },
	func(dir string, files, _ []srcFile) GateResult { return gatePlanMap(dir, files) },
	func(dir string, files, _ []srcFile) GateResult { return gatePerf(dir, files) },
	func(dir string, files, _ []srcFile) GateResult { return gateIntegration(dir, files) },
}

// GateCount is how many gates actually run, for the UI to show instead of a typed number.
func GateCount() int { return len(allGates) }

func RunGates(dir string) ([]GateResult, error) {
	// 179: الفحوصات بتشتغل في المكان اللي فيه ملف المشروع، ولو المشروع كله في مجلد فرعي.
	dir = buildRoot(dir)
	files, err := loadSources(dir)
	if err != nil {
		return nil, err
	}
	var nonTest []srcFile
	for _, f := range files {
		if !f.IsTest {
			nonTest = append(nonTest, f)
		}
	}
	out := make([]GateResult, 0, len(allGates))
	for _, gf := range allGates {
		out = append(out, gf(dir, files, nonTest))
	}
	return out, nil
}

// PassedIDs returns the ids of applicable gates that passed (feed to Memory.Accept).
func PassedIDs(rs []GateResult) []string {
	var out []string
	for _, r := range rs {
		if r.Applicable && r.Passed {
			out = append(out, r.ID)
		}
	}
	return out
}

func SummarizeGates(rs []GateResult) string {
	var b strings.Builder
	for _, r := range rs {
		st := "عدّى"
		switch {
		case !r.Applicable:
			st = "مش ينطبق"
		case !r.Passed:
			st = fmt.Sprintf("فشل (%d)", len(r.Findings))
		}
		fmt.Fprintf(&b, "- %s: %s\n", r.Name, st)
	}
	return b.String()
}

// z248: تشغيل تستات مشروع Node، بالصدق في أربع حالات:
// عدّى / فشل بسبب مكتوب / مفيش سكربت test (اتقالت في اللي قبله) / مكتبات ناقصة
// أو Node مش منصب (غير متحقق، ومش نجاح ومش فشل).
//
// قبل كده: لو node_modules ناقصة والأمر مالقاش المكتبات، اللي كان بيتقال هو
// «npm test فشل» — كدبة، لأن التستات ماشتغلتش أصلاً.
const nodeInstallTimeout = 90 * time.Second

// nodeToolPath: نقطة الحقن اللي التستات بتتحكم فيها بدل ما تتخطى. في الشغل العادي
// هي toolPath نفسها، وفي التست بنخليها تقول «مفيش Node» من غير ما نلمس PATH الجهاز.
var nodeToolPath = toolPath

func runNodeTests(g *GateResult, dir string, notes *[]string) {
	if _, ok := nodeToolPath("node"); !ok {
		g.Unverified = true
		g.Why = "Node مش منصب على الجهاز — تستات المشروع ماتشغلتش، ومفيش قبول من غير تشغيلها"
		*notes = append(*notes, g.Why)
		return
	}
	if !isDir(filepath.Join(dir, "node_modules")) {
		// مفيش node_modules: مابنفترضش إنها موجودة. بنحاول التثبيت مرة بمهلة قصيرة،
		// ولو ماقدرناش بنقول للمستخدم إنه محتاج npm install بدل ما ندّعي نتيجة.
		iout, ierr, iran := run(dir, nodeInstallTimeout, npmBin(), "install", "--no-audit", "--no-fund")
		switch {
		case !iran:
			g.Unverified = true
			g.Why = npmBin() + " مش منصب — مكتبات المشروع ماتنصبتش والاختبارات ماتشغلتش. محتاج npm install."
		case ierr != nil:
			g.Unverified = true
			g.Why = "مكتبات المشروع مش منصبة و«" + npmBin() + " install» مكمّلش: " + firstLine(failText(npmBin()+" install", iout, ierr)) +
				" — محتاج npm install، والاختبارات ماتشغلتش"
		default:
			if nodeDeclaresDeps(dir) {
				*notes = append(*notes, "المكتبات كانت ناقصة واتنصبت: "+npmBin()+" install تمام")
			}
		}
		if g.Unverified {
			*notes = append(*notes, g.Why)
			return
		}
	}
	out, err, ran := run(dir, 5*time.Minute, npmBin(), "test", "--silent")
	if !ran {
		g.Unverified = true
		g.Why = npmBin() + " مش منصب — الاختبارات ماتشغلتش، ومفيش قبول من غير تشغيلها"
		*notes = append(*notes, g.Why)
		return
	}
	if err != nil {
		g.Findings = append(g.Findings, Finding{"", 0, "npm test فشل: " + failText(npmBin()+" test --silent", out, err)})
		return
	}
	*notes = append(*notes, npmBin()+" test — exit 0\n"+headLines(out, 10))
}

// nodeDeclaresDeps: هل package.json بيطلب مكتبات فعلاً؟ المشروع اللي مابيطلبش
// حاجة مش محتاج سطر «المكتبات كانت ناقصة» في التقرير.
func nodeDeclaresDeps(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return false
	}
	var pkg struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if json.Unmarshal(b, &pkg) != nil {
		return false
	}
	return len(pkg.Dependencies)+len(pkg.DevDependencies) > 0
}
