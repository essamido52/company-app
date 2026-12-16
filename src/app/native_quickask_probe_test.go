package app

// z265: تأكيدات الاختصار بقت تقيس السلوك مش النص الحرفي.
//
// قبل كده التستات كانت بتدوّر على «def quick_ask(self):» و«connect(self.quick_ask)»
// بالحرف، فمجرد ما الدالة تاخد بارامتر أو الربط يتحوّل لـlambda التست يقع وهو
// السلوك سليم. هنا بنقرا شجرة البايثون نفسها (ast) ونسأل أسئلة عن البنية:
// الدالة موجودة؟ بتاخد مصدر؟ بتحطه في اللوج؟ الاختصار العام بيناديها بـhotkey؟
// الداخلي بيناديها بالمصدر الافتراضي؟

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// nativeQuickAskProbe: بايثون ستاندرد لايبراري بس (مفيش PySide6)، بيرجّع JSON.
const nativeQuickAskProbe = `
import ast, json, sys
tree = ast.parse(open(sys.argv[1], encoding="utf-8").read())
out = {"found": False, "class": "", "args": [], "defaults": [], "logs_source": False,
       "goto_chat": False, "keyseqs": [], "connects": []}

def chain(node):
    parts = []
    while isinstance(node, ast.Attribute):
        parts.append(node.attr)
        node = node.value
    if isinstance(node, ast.Name):
        parts.append(node.id)
    return ".".join(reversed(parts))

def calls(node):
    for n in ast.walk(node):
        if isinstance(n, ast.Call):
            yield n

def const_str(node):
    return node.value if isinstance(node, ast.Constant) and isinstance(node.value, str) else None

for cls in [n for n in tree.body if isinstance(n, ast.ClassDef)]:
    for fn in [n for n in cls.body if isinstance(n, ast.FunctionDef)]:
        if fn.name != "quick_ask":
            continue
        out["found"] = True
        out["class"] = cls.name
        out["args"] = [a.arg for a in fn.args.args]
        out["defaults"] = [const_str(d) if const_str(d) is not None else "<expr>" for d in fn.args.defaults]
        for c in calls(fn):
            f = c.func
            name = f.id if isinstance(f, ast.Name) else (f.attr if isinstance(f, ast.Attribute) else "")
            if name == "logline" and any(isinstance(n, ast.Name) and n.id == "source" for n in ast.walk(c)):
                out["logs_source"] = True
            if name == "goto" and c.args and const_str(c.args[0]) == "chat":
                out["goto_chat"] = True

for c in calls(tree):
    f = c.func
    if isinstance(f, ast.Attribute) and f.attr == "connect" and c.args:
        arg = c.args[0]
        if isinstance(arg, ast.Attribute) and arg.attr == "quick_ask":
            out["connects"].append({"receiver": chain(f.value), "target": "quick_ask", "arg": ""})
        elif isinstance(arg, ast.Lambda):
            for inner in calls(arg.body):
                fi = inner.func
                if isinstance(fi, ast.Attribute) and fi.attr == "quick_ask":
                    sarg = const_str(inner.args[0]) if inner.args else ""
                    out["connects"].append({"receiver": chain(f.value), "target": "quick_ask", "arg": sarg or ""})
    if isinstance(f, ast.Name) and f.id == "QKeySequence" and c.args:
        s = const_str(c.args[0])
        if s:
            out["keyseqs"].append(s)

print(json.dumps(out))
`

type nativeConnect struct {
	Receiver string `json:"receiver"`
	Target   string `json:"target"`
	Arg      string `json:"arg"`
}

type nativeQuickAskInfo struct {
	Found      bool            `json:"found"`
	Class      string          `json:"class"`
	Args       []string        `json:"args"`
	Defaults   []string        `json:"defaults"`
	LogsSource bool            `json:"logs_source"`
	GotoChat   bool            `json:"goto_chat"`
	KeySeqs    []string        `json:"keyseqs"`
	Connects   []nativeConnect `json:"connects"`
}

// isWindowsStoreStub: python3/python على ويندوز ممكن يكونوا stubs من Microsoft
// Store (WindowsApps) — LookPath بيلاقيهم وبيعدّيهم، والتنفيذ بيرجّع 9009.
func isWindowsStoreStub(path string) bool {
	// بنوحّد الفاصلين: على لينكس ToSlash مابتحوّلش الـbackslash، والمسار جاي من
	// ويندوز، فمن غير التوحيد ده الفحص بيسيب الـstub يعدي.
	l := strings.ToLower(strings.ReplaceAll(filepath.ToSlash(path), "\\", "/"))
	return strings.Contains(l, "/windowsapps/")
}

// resolveProbePython: بيختار مفسّر بايثون للمسبار.
//
// الترتيب: ZAYNOX_PYTHON الأول (الـgate بيصدّره للمفسّر الحقيقي)، وبعده python3
// ثم python. أي مسار stubs بيتخطى، وأي مفسّر لازم يشتغل فعلًا (canRun) قبل ما نستخدمه.
// المفاتيح بتتحقن عشان الحالات دي تتفحص من غير ما نعتمد على بيئة الجهاز.
func resolveProbePython(getenv func(string) string, lookPath func(string) (string, error), canRun func(string) bool) (string, []string) {
	var tried []string
	var cands []string
	if v := strings.TrimSpace(getenv("ZAYNOX_PYTHON")); v != "" {
		cands = append(cands, v, filepath.FromSlash(v))
	}
	for _, name := range []string{"python3", "python"} {
		if p, err := lookPath(name); err == nil {
			cands = append(cands, p)
		} else {
			tried = append(tried, name+": مش موجود")
		}
	}
	seen := map[string]bool{}
	for _, c := range cands {
		if c == "" || seen[c] {
			continue
		}
		seen[c] = true
		if isWindowsStoreStub(c) {
			tried = append(tried, c+": stubs بتاع ويندوز، بيتخطى")
			continue
		}
		if canRun(c) {
			return c, tried
		}
		tried = append(tried, c+": موجود بس مابيشتغلش")
	}
	return "", tried
}

// nativeQuickAsk: بيشغّل مسبار البايثون على ملف الواجهة ويرجّع اللي لقاه.
func nativeQuickAsk(t *testing.T) nativeQuickAskInfo {
	t.Helper()
	path := filepath.Join("..", "..", "native", "zaynox_native.py")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("مش لاقي ملف الواجهة %s: %v", path, err)
	}
	canRun := func(p string) bool {
		return exec.Command(p, "-c", "import ast").Run() == nil
	}
	py, tried := resolveProbePython(os.Getenv, exec.LookPath, canRun)
	if py == "" {
		// غياب بايثون في بيئة الاختبار مش عطل في البرنامج: الفشل الحقيقي هو إن
		// المفسّر موجود والمسبار بيرمي أو البنية مش موجودة.
		t.Skipf("SKIP-PROBE: مفيش مفسّر بايثون شغال (جرّبت: %s)", strings.Join(tried, " | "))
	}
	raw, err := exec.Command(py, "-c", nativeQuickAskProbe, path).Output()
	if err != nil {
		t.Fatalf("مسبار الواجهة فشل بمفسّر %s: %v", py, err)
	}
	var info nativeQuickAskInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		t.Fatalf("مسبار الواجهة رجّع كلام مش مفهوم: %v (%s)", err, string(raw))
	}
	return info
}

// TestProbePythonResolution: اختيار المفسّر نفسه — الحالات اللي كسرت ويندوز.
func TestProbePythonResolution(t *testing.T) {
	env := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}
	look := func(m map[string]string) func(string) (string, error) {
		return func(k string) (string, error) {
			if p, ok := m[k]; ok {
				return p, nil
			}
			return "", os.ErrNotExist
		}
	}
	runOK := func(string) bool { return true }
	runFail := func(string) bool { return false }

	// 1) ZAYNOX_PYTHON متظبط وشغال: بيتاخد الأول حتى لو python3 موجود
	got, _ := resolveProbePython(env(map[string]string{"ZAYNOX_PYTHON": "/opt/py/bin/python"}),
		look(map[string]string{"python3": "/usr/bin/python3"}), runOK)
	if got != "/opt/py/bin/python" {
		t.Errorf("لازم ZAYNOX_PYTHON يتاخد الأول، طلع %q", got)
	}

	// 2) ZAYNOX_PYTHON متظبط بس مش شغال: بينزل للي بعده
	got, tried := resolveProbePython(env(map[string]string{"ZAYNOX_PYTHON": "/bad/python"}),
		look(map[string]string{"python3": "/usr/bin/python3"}),
		func(p string) bool { return p == "/usr/bin/python3" })
	if got != "/usr/bin/python3" {
		t.Errorf("لازم ينزل للمفسّر الشغال، طلع %q (جرّب: %v)", got, tried)
	}

	// 3) stubs بتاع ويندوز بس: بيتخطى والنتيجة فاضية (يعني SKIP مش فشل)
	got, tried = resolveProbePython(env(nil),
		look(map[string]string{
			"python3": `C:\Users\runner\AppData\Local\Microsoft\WindowsApps\python3.exe`,
			"python":  `C:\Users\runner\AppData\Local\Microsoft\WindowsApps\python.exe`,
		}), runOK)
	if got != "" {
		t.Errorf("stubs بتاع ويندوز لازم تتخطى، طلع %q", got)
	}
	if !strings.Contains(strings.Join(tried, " | "), "stubs") {
		t.Errorf("السبب مش مذكور: %v", tried)
	}

	// 4) مفيش أي مفسّر: فاضي، والسبب فيه المحاولات
	got, tried = resolveProbePython(env(nil), look(nil), runOK)
	if got != "" {
		t.Errorf("من غير أي مفسّر لازم ترجع فاضية، طلعت %q", got)
	}
	if len(tried) == 0 {
		t.Errorf("لازم تقول جرّبت إيه")
	}

	// 5) مفسّر موجود بس مابيشتغلش (زي الـstub وقت التنفيذ): مابيتاخدش
	got, _ = resolveProbePython(env(nil), look(map[string]string{"python3": "/stub/python3"}), runFail)
	if got != "" {
		t.Errorf("مفسّر بيرمي مابيتاخدش، طلع %q", got)
	}
}
