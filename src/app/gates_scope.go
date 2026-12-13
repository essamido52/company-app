package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

// 177: المطابقة بين هدف النقطة والفحوصات.
//
// القاعدة القديمة كانت «أي نقطة لازم تعدّي ٣ فحوصات على الأقل»، وده بيخلّي نقطة
// هدفها ملف واحد (go.mod) مستحيلة النجاح، وبيطلب اختبارات من النقطة اللي لسه
// هتكتب الاختبارات. القاعدة الجديدة:
//   - في النقطة: أي فحص اتطبّق وفشل بيرفض. والبناء مطلوب لو النقطة كتبت كود
//     والمشروع بيتَبني أصلًا. الاختبارات مش مطلوبة على مستوى النقطة.
//   - في آخر التشغيل: الفحوصات الكاملة (بناء + اختبارات + تكامل) بتتطبق على
//     المشروع كله، واللي مش موجود منها بيتقال صريح.

// codeExts هي الامتدادات اللي بتعتبر كود حقيقي، مش إعدادات أو مستندات.
var codeExts = map[string]bool{
	".go": true, ".js": true, ".mjs": true, ".cjs": true, ".ts": true, ".tsx": true,
	".jsx": true, ".py": true, ".rs": true, ".java": true, ".cs": true, ".rb": true,
	".php": true, ".c": true, ".cc": true, ".cpp": true, ".h": true, ".hpp": true,
	".swift": true, ".kt": true, ".sh": true, ".sql": true,
}

// isCodeFile reports whether a path is code the checks should build and test.
func isCodeFile(path string) bool {
	return codeExts[strings.ToLower(filepath.Ext(path))]
}

// anyCodeFile reports whether this attempt wrote real code.
func anyCodeFile(files []fileOut) bool {
	for _, f := range files {
		if isCodeFile(f.Path) {
			return true
		}
	}
	return false
}

// isBuildable reports whether this project is the kind a build check can run on.
// It looks at what is on disk now, not only at this reply: the project may already
// carry code from an earlier item.
func isBuildable(dir string, files []fileOut) bool {
	n := map[string]int{}
	for _, f := range files {
		n[strings.ToLower(filepath.Ext(f.Path))]++
	}
	if hasFile(dir, "go.mod") && (n[".go"] > 0 || dirSourceCount(dir, ".go") > 0) {
		return true
	}
	if hasFile(dir, "package.json") || hasFile(dir, "tsconfig.json") {
		return true
	}
	return n[".py"] > 0 || dirSourceCount(dir, ".py") > 0
}

// dirSourceCount counts files with an extension in the project folder, shallow walk.
func dirSourceCount(dir, ext string) int {
	c := 0
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() {
			if d != nil && d.IsDir() && strings.HasPrefix(d.Name(), ".") && p != dir {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(p), ext) {
			c++
		}
		return nil
	})
	return c
}

// VerifyItemGates is the rule for one plan item: nothing that ran may have failed,
// and code has to build. Tests are not demanded here: the item that writes them may
// be the next one, and the whole project is checked at the end of the run.
func VerifyItemGates(dir string, rs []GateResult, files []fileOut, itemText ...string) error {
	byID := map[string]GateResult{}
	for _, r := range rs {
		byID[r.ID] = r
	}
	for _, r := range rs {
		if r.Applicable && !r.Passed && noTestsOnly(r) {
			continue // النقطة دي مش مسؤولة عن كتابة الاختبارات: الفحص النهائي هو اللي بيطلبها
		}
		if r.Applicable && !r.Passed && advisoryGate(r.ID) {
			continue // 198: التغطية ملاحظة مش بوابة على النقطة
		}
		if r.Applicable && !r.Passed && testsGateID(r.ID) && itemIsScaffolding(strings.Join(itemText, " "), files) {
			continue // 204: نقطة تأسيس: تشغيل التستات شغل الفحص النهائي
		}
		if r.Applicable && !r.Passed {
			why := ""
			if len(r.Findings) > 0 {
				why = " — " + firstLine(fmt.Sprint(r.Findings[0].Msg))
			}
			return fmt.Errorf("القبول اتوقف: فحص «%s» فشل%s", r.Name, why)
		}
	}
	if !anyCodeFile(files) {
		return nil // إعدادات/مستندات: الفحص اللي طبق كفاية، والمطلوب إنه يعدي
	}
	if !isBuildable(dir, files) {
		return nil // مشروع لسه مش قابل للبناء (مفيش ملفات كود كفاية)
	}
	if b, ok := byID["build"]; ok && b.Applicable && !b.Passed {
		return errors.New("القبول اتوقف: الكود ماتبناش")
	}
	return nil
}

// VerifyFinalGates is the rule for the end of the run: the whole project, with tests.
// A project that has no tests at all is told so plainly instead of being failed on a
// check that has nothing to run.
func VerifyFinalGates(dir string, rs []GateResult, files []srcFile) (missing []string, err error) {
	for _, r := range rs {
		if r.Unverified {
			missing = append(missing, r.Name+" (غير متحقق: "+r.Why+")")
			continue
		}
		if !r.Applicable || r.Passed {
			continue
		}
		if noTestsOnly(r) {
			missing = append(missing, r.Name)
			continue
		}
		why := ""
		if len(r.Findings) > 0 {
			why = " — " + firstLine(fmt.Sprint(r.Findings[0].Msg))
		}
		return missing, fmt.Errorf("الفحص النهائي فشل: «%s»%s", r.Name, why)
	}
	return missing, nil
}

// 198: advisoryGate is a check that reports a number but does not stop a plan item.
// Coverage is the first one: the threshold was our own default, not a requirement.
func advisoryGate(id string) bool { return id == "coverage" }

// 204: نقطة تأسيس/إعداد (pyproject، package.json، go.mod، __init__، هيكل مجلدات)
// مالهاش علاقة بتشغيل التستات. الفحص بيتأجل للفحص النهائي، مش بيوقف النقطة.
var scaffoldNameRe = regexp.MustCompile(`(?i)(pyproject\.toml|package\.json|go\.mod|requirements\.txt|tsconfig|Cargo\.toml|setup\.py|pom\.xml|build\.gradle|composer\.json|__init__\.py|Gemfile|\.gitignore)`)
var scaffoldWordRe = regexp.MustCompile(`(?i)(تأسيس|إعداد المشروع|اعداد المشروع|هيكل المجلدات|هيكل المشروع|structure|scaffold|bootstrap)`)

func itemIsScaffolding(itemText string, files []fileOut) bool {
	if negCaseNameRe.MatchString(itemText) {
		return false
	}
	if strings.Contains(strings.ToLower(itemText), "تست") || strings.Contains(strings.ToLower(itemText), "test") || strings.Contains(itemText, "اختبار") {
		return false // النقطة نفسها عن الاختبارات: الفحص شغلها
	}
	if scaffoldWordRe.MatchString(itemText) {
		return true
	}
	if len(files) == 0 {
		return false
	}
	cfg := 0
	for _, f := range files {
		if scaffoldNameRe.MatchString(f.Path) {
			cfg++
			continue
		}
		// أي ملف كود فيه منطق حقيقي يعني النقطة مش تأسيس بس
		if codeExt[strings.ToLower(filepath.Ext(f.Path))] && strings.Count(f.Content, "\n") > 12 {
			return false
		}
	}
	return cfg > 0
}

// testsGateID is a check that runs the project's tests. On a scaffolding item it is the
// final check's business, not the item's.
func testsGateID(id string) bool { return id == "tests" || id == "clean-copy" }

// noTestsOnly reports whether a failing check failed only because the project has no
// tests to run. That is a fact to say out loud, not a reason to fail the run.
func noTestsOnly(r GateResult) bool {
	if r.Unverified {
		return true // مفيش أداة أو مفيش أمر معروف: مش فشل، وبيتقال في الفحص النهائي
	}
	if len(r.Findings) == 0 {
		return false
	}
	for _, f := range r.Findings {
		m := fmt.Sprint(f.Msg)
		if !strings.Contains(m, "مفيش ولا اختبار") && !strings.Contains(m, "مفيش اختبار") && !strings.Contains(m, "مفيش سكربت test") {
			return false
		}
	}
	return true
}

// finalChecks runs the whole gate set on the finished project and reports it check by
// check: name, verdict, the command, its exit code, and the first ten lines of output.
// It returns an error only when a check that has something to run actually failed.
func (e *Engine) finalChecks(project, dir string) (unverified []string, err error) {
	e.emit(project, "info", "الفحوصات", "", 0, "بنعمل الفحوصات الكاملة على المشروع بعد ما خلصت النقط")
	rs, gerr := e.Gates(dir)
	if gerr != nil {
		return nil, fmt.Errorf("الفحوصات النهائية ماتشغلتش: %v", gerr)
	}
	for _, r := range rs {
		kind, line := finalCheckLine(r)
		if r.Unverified {
			unverified = append(unverified, r.Name+": "+r.Why)
		}
		if line == "" {
			continue
		}
		e.emit(project, kind, "الفحوصات", "", 0, line)
	}
	files := dirSourceFiles(dir)
	missing, ferr := VerifyFinalGates(dir, rs, files)
	if ferr != nil {
		return unverified, ferr
	}
	if len(missing) > 0 {
		e.emit(project, "info", "الفحوصات", "", 0, "مفيش اختبارات تتشغل على المشروع: "+strings.Join(missing, ", "))
	}
	return unverified, nil
}

// 197: سطر الفحص النهائي بيقول نفس اللي فحوصات النقطة بتقوله: اسم الفحص، والأمر،
// وكود الخروج، وأول أسطر من المخرج. قبل كده كان بيكتب «فشل» بس والتفاصيل تروح
// في مكان تاني، فاللي بيقرا السطر مايعرفش إيه اللي وقع ولا ليه.
func finalCheckLine(r GateResult) (kind, line string) {
	switch {
	case r.Unverified:
		return "info", "فحص " + r.Name + ": غير متحقق: " + r.Why
	case !r.Applicable:
		return "info", ""
	case r.Passed:
		line = "فحص " + r.Name + ": عدّى"
		if r.Note != "" {
			line += " (" + firstLine(r.Note) + ")"
		}
		return "info", line
	case noTestsOnly(r):
		return "info", "فحص " + r.Name + ": مفيش اختبارات في المشروع"
	}
	why := ""
	if len(r.Findings) > 0 {
		why = fmt.Sprint(r.Findings[0].Msg)
	}
	if strings.TrimSpace(why) == "" {
		why = "(الفحص مارجّعش تفاصيل)"
	}
	return "error", "فحص " + r.Name + ": فشل — " + firstLines(why, 10)
}

// 197: مسارات الملفات اللي موجودة فعلًا، عشان الموديل يستورد منها بدل ما يخترع
// مسار زي ../server وهو مش موجود.
func projectPathHint(dir string) string {
	var rels []string
	for _, f := range dirSourceFiles(dir) {
		if !codeExt[strings.ToLower(filepath.Ext(f.Rel))] {
			continue
		}
		rels = append(rels, f.Rel)
	}
	if len(rels) == 0 {
		return ""
	}
	sort.Strings(rels)
	if len(rels) > 40 {
		rels = rels[:40]
	}
	return "\nمسارات الملفات الموجودة فعلًا في المشروع (استورد منها بالنص، ماتخترعش مسار):\n- " + strings.Join(rels, "\n- ") + "\n"
}

// 200: أسماء الدوال الحقيقية في كود المشروع، عشان الموديل يستدعيها بالنص بدل ما
// يعرّف نسخة منها. بتتبني من الشجرة كل محاولة، مش من ذاكرة الموديل.
var goFuncNameRe = regexp.MustCompile(`(?m)^func\s+(?:\([^)]*\)\s*)?(\w+)\s*\(`)

func projectFuncHint(dir string) string {
	files := dirSourceFiles(dir)
	var lines []string
	for _, f := range files {
		if !strings.HasSuffix(strings.ToLower(f.Rel), ".go") || strings.HasSuffix(strings.ToLower(f.Rel), "_test.go") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.Rel)))
		if err != nil {
			continue
		}
		var names []string
		for _, ln := range strings.Split(string(b), "\n") {
			m := goFuncNameRe.FindStringSubmatch(ln)
			if m == nil {
				continue
			}
			names = append(names, m[1])
			if len(names) >= 40 {
				break
			}
		}
		if len(names) == 0 {
			continue
		}
		lines = append(lines, "- "+f.Rel+": "+strings.Join(names, ", "))
		if len(lines) >= 12 {
			break
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "\nالدوال الموجودة فعلًا في كود المشروع (استدعيها بالنص):\n" + strings.Join(lines, "\n") +
		"\nممنوع تعرّف handler أو معالج أو httptest.Handler من عندك، وممنوع تعيد تعريف أي دالة موجودة.\n"
}

// 205: المراجع لازم يشوف محتوى الملفات اللي اتكتبت في المحاولة، مش أسماءها.
// الأصغر الأول (إعدادات وملفات صغيرة) لحد سقف، والباقي أول ٤٠ سطر مع تنبيه إنه ملخص.
func reviewerFilesBlock(files []fileOut, budget int) string {
	if len(files) == 0 {
		return ""
	}
	sorted := make([]fileOut, len(files))
	copy(sorted, files)
	sort.SliceStable(sorted, func(i, j int) bool { return len(sorted[i].Content) < len(sorted[j].Content) })
	var b strings.Builder
	b.WriteString("محتوى الملفات اللي اتكتبت في المحاولة دي (كامل للأصغر، وأول ٤٠ سطر للباقي مع تنبيه إنه ملخص):\n")
	left := budget
	for _, f := range sorted {
		c := strings.TrimRight(f.Content, "\n")
		if c == "" {
			continue
		}
		if len(c) <= left {
			b.WriteString("=== FILE: " + f.Path + " ===\n" + c + "\n=== END ===\n")
			left -= len(c)
			continue
		}
		lines := strings.Split(c, "\n")
		if len(lines) > 40 {
			lines = lines[:40]
		}
		b.WriteString("=== FILE: " + f.Path + " (ملخص: أول " + fmt.Sprint(len(lines)) + " سطر، الملف أطول من ميزانية السياق) ===\n" +
			strings.Join(lines, "\n") + "\n=== END ===\n")
	}
	if left < 0 {
		left = 0
	}
	return b.String()
}

// headLines keeps the first n lines of a tool's output for the log.
func headLines(s string, n int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "(مخرج فاضي)"
	}
	ls := strings.Split(s, "\n")
	if len(ls) > n {
		ls = append(ls[:n], "…")
	}
	return strings.Join(ls, "\n")
}

// failText is the one shape for a failed check: the exact command, its exit code and
// the first ten lines it printed. 177: the old shape produced "go test فشل: " with
// nothing after it, which told the owner and the model nothing at all.
func failText(cmdline, out string, err error) string {
	code := "?"
	if err != nil {
		code = err.Error()
	}
	return cmdline + " — " + code + "\n" + headLines(out, 10)
}

// itemFailedGates is the item-level failure list: a check that failed only because the
// project has no tests yet is not this item's failure, it is the final check's business.
func itemFailedGates(rs []GateResult) (ids []string, text string) {
	var b strings.Builder
	for _, r := range rs {
		if !r.Applicable || r.Passed || noTestsOnly(r) || advisoryGate(r.ID) {
			continue
		}
		ids = append(ids, r.ID)
		b.WriteString("فحص فشل: " + r.Name + "\n")
		for i, f := range r.Findings {
			if i >= 8 {
				break
			}
			b.WriteString("  - " + f.Msg + "\n")
		}
		if r.Note != "" {
			b.WriteString("  " + r.Note + "\n")
		}
	}
	return ids, b.String()
}

// defaultsNote keeps the reviewer's line about a value it accepted as a default, so a
// decision the spec left open is written in the log instead of disappearing.
func defaultsNote(review string) string {
	for _, ln := range strings.Split(review, "\n") {
		l := strings.TrimSpace(ln)
		if strings.HasPrefix(strings.ToUpper(l), "NOTES:") {
			return strings.TrimSpace(l[len("NOTES:"):])
		}
	}
	return ""
}

// formatWrittenGo runs gofmt -w on the Go files this attempt wrote, before any check
// reads them. A formatter that is not installed is skipped; a formatter that errors is
// said out loud, and the lint gate still reports the file.
func formatWrittenGo(dir string, wrote []string, note func(string)) {
	for _, rel := range wrote {
		if !strings.EqualFold(filepath.Ext(rel), ".go") {
			continue
		}
		out, err, ran := run(dir, 30*time.Second, "gofmt", "-w", filepath.FromSlash(rel))
		if !ran {
			return
		}
		if err != nil {
			note("gofmt فشل على " + rel + ": " + headLines(out, 5))
		}
	}
}

// writtenFile is one file an attempt wrote, with what is needed to undo it.
type writtenFile struct {
	Path    string
	Stamp   string
	Existed bool
}

// npmBin is npm.cmd on Windows: a bare "npm" cannot be started there.
func npmBin() string {
	if runtime.GOOS == "windows" {
		return "npm.cmd"
	}
	return "npm"
}

// nodeTestScript reports whether package.json carries a real test script. A missing
// script is a fact to say plainly, never a failure.
func nodeTestScript(dir string) (bool, string) {
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return false, "package.json مش مقروء"
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(b, &pkg) != nil {
		return false, "package.json مش JSON صالح"
	}
	s := strings.TrimSpace(pkg.Scripts["test"])
	if s == "" || strings.Contains(s, "no test specified") {
		return false, "مفيش سكربت test في package.json"
	}
	return true, ""
}

// isDir reports whether a path is a folder.
func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// dirSourcesForTest loads the project's source files the way the gates see them.
func dirSourcesForTest(t *testing.T, dir string) []srcFile {
	t.Helper()
	files, err := loadSources(dir)
	if err != nil {
		t.Fatal(err)
	}
	return files
}
