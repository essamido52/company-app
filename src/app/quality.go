package app

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// 191: قوة رد الموديل نفسها. أربع قواعد: الصيغة إلزامية، مفيش خروج عن نطاق النقطة،
// الحلول التافهة مابتتقبلش، وفشل go test بيتبعت بسبب حقيقي مش بإعادة زي ما هو.

var (
	skipRe   = regexp.MustCompile(`(?i)(t\.Skip\w*\(|\.skip\(|\bit\.skip\b|\btest\.skip\b|@unittest\.skip|pytest\.mark\.skip|@pytest\.mark\.skip)`)
	assertRe = regexp.MustCompile(`(?i)(t\.(Fatal|Error|Fatalf|Errorf)\b|assert|expect\(|require\.|\bassertEqual|\bassertTrue|\bshould\b)`)
	failRe   = regexp.MustCompile(`(?m)^\s*--- FAIL: (\S+)|(?m)^(\S+\.(?:go|js|ts|py|rs|java|cs)):(\d+):(\d+)?:?\s*(.+)$|(?m)^panic: (.+)$`)
	serverRe = regexp.MustCompile(`(?i)(ListenAndServe|http\.HandleFunc|http\.Handle\(|httptest\.|app\.listen|app\.get\(|app\.post\(|@app\.route|flask\.Flask|FastAPI\(|createServer\()|:\d{2,5}\b`)
)

// trivialTestIssues flags test files whose tests prove nothing: skipped forever, or no
// assertion at all. A test that cannot fail is not a test.
func trivialTestIssues(files []srcFile) []Finding {
	var out []Finding
	for _, f := range files {
		if !f.IsTest {
			continue
		}
		body := strings.Join(f.Lines, "\n")
		skips := len(skipRe.FindAllString(body, -1))
		asserts := len(assertRe.FindAllString(body, -1))
		switch {
		case skips > 0 && asserts == 0:
			out = append(out, Finding{f.Rel, 0, "الاختبارات متخطّاة من غير أي تأكيد حقيقي (" + itoa(skips) + " تخطي، صفر تأكيد)"})
		case asserts == 0:
			out = append(out, Finding{f.Rel, 0, "اختبار من غير أي تأكيد: مش ممكن يفشل، فمش بيثبت حاجة"})
		}
	}
	return out
}

// gateTrivial is the check that refuses work which cannot be wrong.
func gateTrivial(files []srcFile) GateResult {
	id, name := "trivial", "كشف الحلول التافهة (تستات متخطّاة أو بلا تأكيد)"
	f := trivialTestIssues(files)
	return GateResult{ID: id, Name: name, Applicable: len(files) > 0, Passed: len(f) == 0, Findings: f}
}

// itemWantsServer says whether the item asks for an HTTP surface on purpose. 194:
// bare "http" matched a package name like health-http-service and demanded a handler
// inside package.json. Only an explicit server/port/endpoint request counts.
func itemWantsServer(text string) bool {
	// 194: كلمة لازم تبقى كلمة لوحدها. "src/server.js" مسار ملف، مش طلب سيرفر.
	if serverWordRe.MatchString(text) || endpointRe.MatchString(text) {
		return true
	}
	// 195: «طلب HTTP» أو «HTTP» مع كلام عن اختبار/مسار = طلب HTTP واضح، حتى لو
	// مفيش كلمة سيرفر. الاسم لوحده (health-http-service) مش كفاية.
	l := strings.ToLower(text)
	if strings.Contains(l, "http") {
		for _, k := range []string{"اختبار", "تست", "test", "طلب", "response", "استجابة", "مسار"} {
			if strings.Contains(l, k) {
				return true
			}
		}
	}
	return false
}

// itemIsTestWork says whether this item (or this reply) is about tests. 195: a test
// file may start a server or use httptest; that is not out-of-scope work.
func itemIsTestWork(itemText string, files []fileOut) bool {
	l := strings.ToLower(itemText)
	for _, k := range []string{"main_test.go", "_test.", ".test.", ".spec.", "test/", "tests/", "ملف تست", "ملف اختبار", "اختبارات", "اكتب تست", "توسيع الاختبار", "وسّع الاختبار"} {
		if strings.Contains(l, k) {
			return true
		}
	}
	code, nonTest := 0, 0
	for _, f := range files {
		if !isCodeFile(f.Path) {
			continue
		}
		code++
		base := strings.ToLower(filepath.Base(f.Path))
		if strings.Contains(base, "_test.") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
			continue
		}
		nonTest++
	}
	return code > 0 && nonTest == 0
}

// serverWordRe: طلب صريح لسيرفر/منفذ/endpoint، بكلمة مستقلة مش جوه مسار.
var serverWordRe = regexp.MustCompile(`(?i)(^|[^\p{L}/_\-])(سيرفر|خادم|server|endpoint|منفذ|port|listen|يستمع|route|handler|http service|خدمة http)([^\p{L}/_\-]|$)`)

// itemScopeViolation refuses a reply that does the item's job plus work the item never
// asked for: a server and a port when the item is not about one.
func itemScopeViolation(itemText string, files []fileOut) string {
	if itemWantsServer(itemText) {
		return ""
	}
	// 195: نقطة عن ملف تست، أو رد كله ملفات تست: من حق التست يشغّل سيرفر أو يستخدم
	// httptest. ده مش خروج عن النطاق، وكان بيوقف نقط اختبار حقيقية.
	if itemIsTestWork(itemText, files) {
		return ""
	}
	for _, f := range files {
		if !isCodeFile(f.Path) {
			continue
		}
		if serverRe.MatchString(f.Content) {
			return "خارج نطاق النقطة: النقطة مش عن سيرفر ولا منفذ، والملف " + f.Path + " فيه سيرفر/منفذ. نفّذ اللي النقطة طلبته بس"
		}
	}
	return ""
}

// endpointRe finds an endpoint the item really names (e.g. "/health"): it must stand
// on its own, so a file path like src/server.js is never read as the path "/server".
var endpointRe = regexp.MustCompile(`(?:^|[\s"'«(])/[a-z][a-z0-9_\-]{1,30}(?:/[a-z0-9_\-]+)*`)

// hasNonConfigCode reports whether the reply contains real code (not only config/docs).
func hasNonConfigCode(files []fileOut) bool {
	for _, f := range files {
		if isCodeFile(f.Path) {
			return true
		}
	}
	return false
}

// itemIsConfigOrTest says whether this item is about config files or tests, which have
// their own checks and must never be asked for an HTTP handler.
func itemIsConfigOrTest(itemText string, files []fileOut) bool {
	l := strings.ToLower(itemText)
	for _, k := range []string{"package.json", "go.mod", "go.sum", "pyproject.toml", "setup.py", "requirements.txt", "cargo.toml", "composer.json", "gemfile", "makefile", "tsconfig.json", ".csproj", "readme", "docs", "مستند", "ملف إعداد", "ملف تست", "test file", "_test.", ".test.", "spec."} {
		if strings.Contains(l, k) {
			return true
		}
	}
	// ولا رد كله إعدادات/تست: مفيش كود يتطلب handler
	code := false
	for _, f := range files {
		if !isCodeFile(f.Path) {
			continue
		}
		base := strings.ToLower(filepath.Base(f.Path))
		if strings.Contains(base, "_test.") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
			continue
		}
		code = true
	}
	return !code
}

// helloWorldViolation refuses a reply that does nothing when the item asked for a
// real surface: no handler, no route, no HTTP at all.
func helloWorldViolation(itemText string, files []fileOut) string {
	if !itemWantsServer(itemText) {
		return ""
	}
	// 194: نقطة هدفها ملف إعدادات أو ملف تست مش مطالبة بـhandler. الرد الصح في نقطة
	// تست ممكن يكون httptest.NewRecorder من غير أي ListenAndServe.
	if !hasNonConfigCode(files) || itemIsConfigOrTest(itemText, files) {
		return ""
	}
	named := ""
	if m := endpointRe.FindString(strings.ToLower(itemText)); m != "" {
		named = strings.TrimLeft(m, " \t\"'«(") // الفاصل اللي قبل المسار مش جزء منه
	}
	anyServer := false
	for _, f := range files {
		if isCodeFile(f.Path) && serverRe.MatchString(f.Content) {
			anyServer = true
			if named == "" || strings.Contains(strings.ToLower(f.Content), named) {
				return ""
			}
		}
	}
	if !anyServer {
		return "الكود مابيعملش اللي النقطة طلبته: النقطة بتطلب سيرفر/endpoint ومفيش أي handler ولا route ولا HTTP في الرد"
	}
	return "الكود مفيهوش المسار اللي النقطة طلبته (" + named + ")"
}

// filesHash is the fingerprint of a whole reply's files, used to refuse sending the
// exact same content twice.
func filesHash(files []fileOut) string {
	h := sha256.New()
	for _, f := range files {
		fmt.Fprintf(h, "%s\x00%s\x00", f.Path, f.Content)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// testFailureDigest keeps the lines that say what really broke: failing tests, compiler
// errors and panics. The next attempt gets this, not the whole log.
func testFailureDigest(text string) string {
	var out []string
	for _, ln := range strings.Split(text, "\n") {
		t := strings.TrimSpace(ln)
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "--- FAIL:") || strings.HasPrefix(t, "panic:") ||
			strings.Contains(t, ".go:") || strings.Contains(t, ".py:") || strings.Contains(t, ".js:") ||
			strings.HasPrefix(t, "# ") || strings.HasPrefix(t, "FAIL") {
			out = append(out, t)
		}
		if len(out) >= 12 {
			break
		}
	}
	return strings.Join(out, "\n")
}

// gateFailureDigest finds the first failing check and returns its real reason, compact.
func gateFailureDigest(rs []GateResult) string {
	for _, r := range rs {
		if !r.Applicable || r.Passed || len(r.Findings) == 0 {
			continue
		}
		if d := testFailureDigest(r.Findings[0].Msg); d != "" {
			return r.Name + ":\n" + d
		}
	}
	return ""
}

// ---------------------------------------------------------------- 199: شكل تستات الحالة السلبية

// 199: الموديل كتب تستات «المفروض تفشل» بتنادي نفس دالة التأكيد اللي جواها t.Errorf،
// فبدل ما تثبت إن التحقق شغال، هي اللي فشّلت go test:
//
//	--- FAIL: TestHealthHandlerRejectsUnexpectedStatus/assertion: status = 503, want 200
//
// القاعدة: التحقق بيرجع error، والتست بيتأكد إنه مش nil. أي t.Errorf/Fatalf جوه
// حالة سلبية من غير فحص للـerror هو الغلط اللي بيترفض.
var (
	goAnyFuncRe     = regexp.MustCompile(`(?m)^func\s+(\w+)\s*\(`)
	negCaseNameRe   = regexp.MustCompile(`(?i)(reject|invalid|fail|bad|error|negative|unexpected|wrong|mismatch)`)
	assertFailRe    = regexp.MustCompile(`\bt\.(Errorf|Error|Fatalf|Fatal)\s*\(`)
	errCheckedRe    = regexp.MustCompile(`err\s*(!=\s*nil|==\s*nil)|errors\.Is\(|wantErr`)
	handlerDeclRe   = regexp.MustCompile(`(?m)^func\s+(\w*[Hh]andler\w*)\s*\(`)
	goTestFileTail  = "_test.go"
	noErrCheckIssue = "تست الحالة السلبية بيفشّل go test بنفسه بدل ما يثبت إن التحقق شغال.\n" +
		"القاعدة: دالة التحقق ترجّع error، والتست بيتأكد إنه مش nil. ممنوع t.Errorf أو t.Fatalf جوه الحالة السلبية."
)

// negativeCaseStyleProblem returns why a reply's tests are shaped wrong, or "".
func negativeCaseStyleProblem(files []fileOut) string {
	for _, f := range files {
		if !strings.HasSuffix(strings.ToLower(f.Path), goTestFileTail) {
			continue
		}
		helpers, tests := splitGoFuncs(f.Content)
		for _, tn := range tests.order {
			if !strings.HasPrefix(tn, "Test") || !negCaseNameRe.MatchString(tn) {
				continue
			}
			body := tests.body[tn]
			if errCheckedRe.MatchString(body) {
				continue
			}
			fails := assertFailRe.MatchString(body)
			if !fails {
				// دالة مساعدة بتستخدم t.Errorf وبتتنادى من الحالة السلبية: نفس الغلط
				for hn, hb := range helpers {
					if strings.Contains(body, hn+"(") && assertFailRe.MatchString(hb) {
						fails = true
						break
					}
				}
			}
			if !fails {
				continue
			}
			return "مرفوض (" + f.Path + "): " + tn + " — " + noErrCheckIssue
		}
	}
	return ""
}

type goFuncSet struct {
	order []string
	body  map[string]string
}

// splitGoFuncs slices a Go file into its top-level functions: helpers and tests.
func splitGoFuncs(src string) (helpers map[string]string, tests goFuncSet) {
	tests.body = map[string]string{}
	helpers = map[string]string{}
	locs := goAnyFuncRe.FindAllStringSubmatchIndex(src, -1)
	for i, m := range locs {
		name := src[m[2]:m[3]]
		end := len(src)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		body := src[m[0]:end]
		if strings.HasPrefix(name, "Test") {
			tests.order = append(tests.order, name)
			tests.body[name] = body
			continue
		}
		helpers[name] = body
	}
	return helpers, tests
}

// handlerCopyProblem flags a test that defines its own version of a handler the real
// project code already declares: the test then passes even when main.go is broken.
func handlerCopyProblem(files []fileOut) string {
	real := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(strings.ToLower(f.Path), goTestFileTail) {
			continue
		}
		for _, m := range handlerDeclRe.FindAllStringSubmatch(f.Content, -1) {
			real[strings.ToLower(m[1])] = true
		}
	}
	if len(real) == 0 {
		return ""
	}
	for _, f := range files {
		if !strings.HasSuffix(strings.ToLower(f.Path), goTestFileTail) {
			continue
		}
		for _, m := range handlerDeclRe.FindAllStringSubmatch(f.Content, -1) {
			name := strings.ToLower(m[1])
			for rn := range real {
				if name == rn || name == "test"+rn || name == "fake"+rn || name == "stub"+rn || name == "mock"+rn {
					return "مرفوض (" + f.Path + "): التست بيعرّف معالج بنفسه (" + m[1] + ") بدل ما يستدعي المعالج الحقيقي اللي main.go بيسجّله"
				}
			}
		}
	}
	return ""
}
