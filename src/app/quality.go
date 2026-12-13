package app

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
)

// 191: قوة رد الموديل نفسها. أربع قواعد: الصيغة إلزامية، مفيش خروج عن نطاق النقطة،
// الحلول التافهة مابتتقبلش، وفشل go test بيتبعت بسبب حقيقي مش بإعادة زي ما هو.

var (
	skipRe   = regexp.MustCompile(`(?i)(t\.Skip\w*\(|\.skip\(|\bit\.skip\b|\btest\.skip\b|@unittest\.skip|pytest\.mark\.skip|@pytest\.mark\.skip)`)
	assertRe = regexp.MustCompile(`(?i)(t\.(Fatal|Error|Fatalf|Errorf)\b|assert|expect\(|require\.|\bassertEqual|\bassertTrue|\bshould\b)`)
	failRe   = regexp.MustCompile(`(?m)^\s*--- FAIL: (\S+)|(?m)^(\S+\.(?:go|js|ts|py|rs|java|cs)):(\d+):(\d+)?:?\s*(.+)$|(?m)^panic: (.+)$`)
	serverRe = regexp.MustCompile(`(?i)(ListenAndServe|http\.HandleFunc|http\.Handle\(|app\.listen|app\.get\(|app\.post\(|@app\.route|flask\.Flask|FastAPI\(|createServer\()|:\d{2,5}\b`)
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

// itemWantsServer says whether the item itself is about an HTTP surface.
func itemWantsServer(text string) bool {
	l := strings.ToLower(text)
	for _, k := range []string{"سيرفر", "server", "endpoint", "http", "منفذ", "port", "/health", "api", "route", "handler"} {
		if strings.Contains(l, k) {
			return true
		}
	}
	return false
}

// itemScopeViolation refuses a reply that does the item's job plus work the item never
// asked for: a server and a port when the item is not about one.
func itemScopeViolation(itemText string, files []fileOut) string {
	if itemWantsServer(itemText) {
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

// itemWantsEndpoint pulls the endpoint the item names, if any (e.g. /health).
var endpointRe = regexp.MustCompile(`/[a-z][a-z0-9_-]{1,30}`)

// helloWorldViolation refuses a reply that does nothing when the item asked for a
// real surface: no handler, no route, no HTTP at all.
func helloWorldViolation(itemText string, files []fileOut) string {
	if !itemWantsServer(itemText) {
		return ""
	}
	named := ""
	if m := endpointRe.FindString(strings.ToLower(itemText)); m != "" {
		named = m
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
