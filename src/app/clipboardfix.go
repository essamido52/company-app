package app

// C14: paste an error and get a short analysis back: what kind of error it is,
// the line that matters, the file and line number, and the next steps. Pure text
// work, no model call, so it answers instantly.

import (
	"net/http"
	"regexp"
	"strings"
)

type scClipAnalysis struct {
	OK         bool     `json:"ok"`
	Kind       string   `json:"kind"`
	Summary    string   `json:"summary"`
	KeyLine    string   `json:"key_line,omitempty"`
	File       string   `json:"file,omitempty"`
	Line       int      `json:"line,omitempty"`
	Hints      []string `json:"hints"`
	Confidence string   `json:"confidence"`
}

var scFileLineRe = regexp.MustCompile(`([A-Za-z0-9_./\\-]+\.(?:go|js|mjs|cjs|ts|tsx|jsx|py|rb|java|rs|php|cs|json|yaml|yml)):(\d+)`)

type scErrRule struct {
	Kind    string
	Needles []string
	Summary string
	Hints   []string
}

var scErrRules = []scErrRule{
	{"go-panic", []string{"panic:", "goroutine 1 [running]"}, "البرنامج وقع بـ panic في Go", []string{
		"شوف أول سطر بعد panic:، هو اللي بيقول سبب الوقوع",
		"لو السبب nil pointer، اتأكد إن القيمة اتعملها تهيئة قبل الاستخدام",
		"شغل الاختبارات: go test ./... وبص على أول فشل",
	}},
	{"go-build", []string{"cannot use", "undefined:", "declared and not used", "too many arguments", "missing return"}, "خطأ بناء في Go (الكود مش بيتكومبايل)", []string{
		"اقرا السطر اللي فيه الملف والرقم، الخطأ هناك بالظبط",
		"undefined يعني الاسم مش معرّف أو الـ import ناقص",
		"declared and not used يعني متغير مش مستخدم، امسحه أو استخدمه",
	}},
	{"python-traceback", []string{"Traceback (most recent call last)", "ModuleNotFoundError", "IndentationError", "SyntaxError"}, "خطأ Python (traceback)", []string{
		"آخر سطر في الـ traceback هو نوع الخطأ ورسالته",
		"لو ModuleNotFoundError، نصّب المكتبة أو صحح اسم الـ import",
		"لو IndentationError، بص على المسافات في السطر المذكور",
	}},
	{"node-error", []string{"TypeError", "ReferenceError", "SyntaxError: ", "RangeError"}, "خطأ JavaScript / Node", []string{
		"أول سطر بيقول نوع الخطأ، واللي بعده بيقول الملف والسطر",
		"لو Cannot read properties of undefined، فيه قيمة رجعت فاضية، اطبعها قبل الاستخدام",
		"شغل node --test أو npm test وشوف أول فشل",
	}},
	{"npm-error", []string{"npm ERR!", "npm error"}, "خطأ npm (تنصيب أو سكربت)", []string{
		"دور على أول سطر npm ERR!، هو السبب الحقيقي",
		"لو ENOENT، فيه ملف أو سكربت ناقص في package.json",
		"امسح node_modules و package-lock.json وجرب npm install تاني",
	}},
	{"port-in-use", []string{"EADDRINUSE", "address already in use", "Only one usage of each socket address"}, "البورت مشغول ببرنامج تاني", []string{
		"اقفل البرنامج اللي شغال على نفس البورت، أو غيّر البورت",
		"على ويندوز: netstat -ano | findstr :8080 وبعدها taskkill /PID الرقم /F",
	}},
	{"permission", []string{"EACCES", "permission denied", "Access is denied", "EPERM"}, "مشكلة صلاحيات (permission)", []string{
		"اتأكد إن البرنامج مش محتاج صلاحيات أدمن للفولدر ده",
		"على ويندوز جرب تشغيل الترمنال كـ Run as administrator",
		"على لينكس: شوف مالك الملف بـ ls -l",
	}},
	{"module-missing", []string{"Cannot find module", "MODULE_NOT_FOUND"}, "موديول ناقص (module not found)", []string{
		"نصّب الحزمة: npm install اسم-الحزمة",
		"اتأكد إن الاسم مكتوب صح في الـ import",
	}},
	{"network", []string{"ENOTFOUND", "ECONNREFUSED", "ETIMEDOUT", "getaddrinfo"}, "مشكلة شبكة أو DNS", []string{
		"اتأكد إن النت شغال والاسم مكتوب صح",
		"ECONNREFUSED يعني الخدمة مش شغالة على البورت ده",
	}},
	{"git", []string{"fatal: ", "error: failed to push", "not a git repository"}, "خطأ git", []string{
		"اقرا سطر fatal: الأول، هو اللي بيقول السبب",
		"لو not a git repository، اعمل git init في فولدر المشروع",
	}},
	{"docker", []string{"docker:", "Cannot connect to the Docker daemon"}, "خطأ Docker", []string{
		"اتأكد إن Docker شغال",
		"على ويندوز افتح Docker Desktop واستنى يخلص تحميل",
	}},
}

// scAnalyzeClipboard classifies pasted error text.
func scAnalyzeClipboard(text string) scClipAnalysis {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return scClipAnalysis{OK: false, Kind: "empty", Summary: "مفيش نص. الصق رسالة الخطأ الأول.", Hints: []string{"انسخ رسالة الخطأ كاملة والصقها هنا"}}
	}
	lines := strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n")
	res := scClipAnalysis{OK: true, Kind: "unknown", Summary: "مش واضح نوع الخطأ من النص ده", Confidence: "low"}
	for _, rule := range scErrRules {
		for _, n := range rule.Needles {
			if strings.Contains(trimmed, n) {
				res.Kind, res.Summary, res.Hints, res.Confidence = rule.Kind, rule.Summary, rule.Hints, "high"
				break
			}
		}
		if res.Confidence == "high" {
			break
		}
	}
	// the key line: first line that looks like an error, else the longest one
	for _, ln := range lines {
		l := strings.TrimSpace(ln)
		if l == "" {
			continue
		}
		low := strings.ToLower(l)
		if strings.Contains(low, "error") || strings.Contains(low, "panic") || strings.Contains(low, "fatal") || strings.Contains(low, "exception") || strings.Contains(low, "traceback") {
			res.KeyLine = l
			break
		}
	}
	if res.KeyLine == "" {
		for _, ln := range lines {
			if l := strings.TrimSpace(ln); len(l) > len(res.KeyLine) {
				res.KeyLine = l
			}
		}
	}
	if m := scFileLineRe.FindStringSubmatch(trimmed); m != nil {
		res.File = strings.ReplaceAll(m[1], "\\", "/")
		res.Line = 0
		for _, c := range m[2] {
			res.Line = res.Line*10 + int(c-'0')
		}
	}
	if res.Confidence != "high" {
		res.Hints = []string{
			"الصق الرسالة كاملة من أولها، عادة أول سطر أو آخر سطر هو السبب",
			"لو الكود بتاعك، شغل الاختبارات وشوف أول فشل",
		}
	}
	r := []rune(res.KeyLine)
	if len(r) > 300 {
		res.KeyLine = string(r[:300]) + "..."
	}
	return res
}

func (g *Gateway) handleClipboardAnalyze(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		jsonOut(w, map[string]any{"ok": true, "hint": "الصق نص الخطأ في POST وهتلاقي تحليل مختصر على طول."})
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	jsonOut(w, scAnalyzeClipboard(in.Text))
}
