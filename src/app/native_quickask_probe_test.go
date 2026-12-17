package app

// z265: تأكيدات الاختصار بقت تقيس السلوك مش النص الحرفي.
//
// قبل كده التستات كانت بتدوّر على «def quick_ask(self):» و«connect(self.quick_ask)»
// بالحرف، فمجرد ما الدالة تاخد بارامتر أو الربط يتحوّل لـlambda التست يقع وهو
// السلوك سليم. هنا بنقرا شجرة البايثون نفسها (ast) ونسأل أسئلة عن البنية:
// الدالة موجودة؟ بتاخد مصدر؟ بتحطه في اللوج؟ الاختصار العام بيناديها بـhotkey؟
// الداخلي بيناديها بالمصدر الافتراضي؟

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

// probeForms: الصيغ اللي بنجرّب بيها المفسّر. الترتيب مهم: العادي الأول، وبعده
// -I (بيتجاهل PYTHONHOME/PYTHONPATH، وأشهر سبب لرفض مفسّر شغال على CI)، وبعده -E -s.
var probeForms = [][]string{
	{"-c", "import ast"},
	{"-I", "-c", "import ast"},
	{"-E", "-s", "-c", "import ast"},
}

// probeRun: نتيجة تجربة صيغة واحدة.
type probeRun struct {
	OK     bool
	Reason string
}

// pyChoice: نتيجة اختيار المفسّر.
type pyChoice struct {
	Path     string   // المفسّر الشغال (فاضي لو مفيش)
	Pre      []string // الصيغة اللي نجحت
	Tried    []string // كل اللي جرّبناه (للسطر المطبوع)
	Rejected []string // مسارات موجودة واترفضت — وجودهم معناه فشل مش SKIP
}

// cleanEnv: بيئة الأمر من غير PYTHONHOME/PYTHONPATH/PYTHONSTARTUP، لأنهم أشهر
// سبب إن مفسّر شغال يرفض يشتغل في بيئة CI.
func cleanEnv(env []string) []string {
	drop := map[string]bool{"PYTHONHOME": true, "PYTHONPATH": true, "PYTHONSTARTUP": true, "PYTHONNOUSERSITE": true}
	out := make([]string, 0, len(env))
	for _, kv := range env {
		name := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			name = kv[:i]
		}
		if drop[strings.ToUpper(name)] {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// runProbeForm: بيشغّل صيغة واحدة وبيرجّع سبب الفشل كامل (كود الخروج + stderr + مهلة).
func runProbeForm(path string, pre []string, env []string, timeout time.Duration) probeRun {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, append(append([]string{}, pre...), "-c", "import ast")...)
	cmd.Env = env
	var stderr, stdout bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = &stdout
	err := cmd.Run()
	if err == nil {
		return probeRun{OK: true}
	}
	reason := fmt.Sprintf("الصيغة %q: %v", strings.Join(pre, " "), err)
	if ctx.Err() == context.DeadlineExceeded {
		reason += fmt.Sprintf(" (خرج بالمهلة بعد %s)", timeout)
	}
	if se := strings.TrimSpace(stderr.String()); se != "" {
		if len(se) > 400 {
			se = se[:400] + "…"
		}
		reason += "; stderr: " + strings.ReplaceAll(se, "\n", " / ")
	}
	if so := strings.TrimSpace(stdout.String()); so != "" {
		if len(so) > 200 {
			so = so[:200] + "…"
		}
		reason += "; stdout: " + strings.ReplaceAll(so, "\n", " / ")
	}
	return probeRun{Reason: reason}
}

// resolveProbePython: بيختار مفسّر بايثون للمسبار.
//
// الترتيب: ZAYNOX_PYTHON الأول (الـgate بيصدّره)، وبعده python3 ثم python ثم py -3.
// stubs بتاع ويندوز بتتخطى، وكل مفسّر بيتجرّب بثلاث صيغ. مفسّر موجود واترفض كله
// بيتسجل في Rejected — واللي بيستخدم الدالة بيعتبر ده فشل، مش SKIP.
func resolveProbePython(getenv func(string) string, lookPath func(string) (string, error),
	canRun func(path string, pre []string) probeRun) pyChoice {
	out := pyChoice{}
	var cands []struct {
		path string
		pre  []string
	}
	if v := strings.TrimSpace(getenv("ZAYNOX_PYTHON")); v != "" {
		cands = append(cands, struct {
			path string
			pre  []string
		}{v, nil}, struct {
			path string
			pre  []string
		}{filepath.FromSlash(v), nil})
	}
	for _, name := range []string{"python3", "python", "py"} {
		p, err := lookPath(name)
		if err != nil {
			out.Tried = append(out.Tried, name+": مش موجود")
			continue
		}
		var pre []string
		if name == "py" {
			pre = []string{"-3"}
		}
		cands = append(cands, struct {
			path string
			pre  []string
		}{p, pre})
	}
	seen := map[string]bool{}
	for _, c := range cands {
		if c.path == "" || seen[c.path] {
			continue
		}
		seen[c.path] = true
		if isWindowsStoreStub(c.path) {
			out.Tried = append(out.Tried, c.path+": stubs بتاع ويندوز، بيتخطى")
			continue
		}
		var last probeRun
		for _, form := range probeForms {
			full := append(append([]string{}, c.pre...), form...)
			last = canRun(c.path, full)
			if last.OK {
				out.Path = c.path
				out.Pre = full[:len(full)-2] // من غير -c "import ast"
				out.Tried = append(out.Tried, c.path+": شغال بالصيغة "+strings.Join(full, " "))
				return out
			}
		}
		out.Tried = append(out.Tried, c.path+": موجود بس مابيشتغلش")
		out.Rejected = append(out.Rejected, c.path+": "+last.Reason)
	}
	return out
}

// nativeQuickAsk: بيشغّل مسبار البايثون على ملف الواجهة ويرجّع اللي لقاه.
func nativeQuickAsk(t *testing.T) nativeQuickAskInfo {
	t.Helper()
	path := filepath.Join("..", "..", "native", "zaynox_native.py")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("مش لاقي ملف الواجهة %s: %v", path, err)
	}
	env := cleanEnv(os.Environ())
	canRun := func(p string, pre []string) probeRun {
		return runProbeForm(p, pre, env, 30*time.Second)
	}
	ch := resolveProbePython(os.Getenv, exec.LookPath, canRun)
	if ch.Path == "" {
		if len(ch.Rejected) > 0 {
			// مفسّر حقيقي موجود واترفض: ده مش سبب يتخطى، ده عطل لازم يبان.
			t.Fatalf("مفسّر بايثون موجود بس مابيشتغلش (الفحص محتاجه):\n%s", strings.Join(ch.Rejected, "\n"))
		}
		// غياب بايثون في بيئة الاختبار مش عطل في البرنامج.
		t.Skipf("ENV-SKIP: SKIP-PROBE: مفيش مفسّر بايثون على الجهاز (جرّبت: %s)", strings.Join(ch.Tried, " | "))
	}
	args := append(append([]string{}, ch.Pre...), "-c", nativeQuickAskProbe, path)
	cmd := exec.Command(ch.Path, args...)
	// نفس البيئة المنضّفة اللي اتفحص بيها: من غير PYTHONHOME/PYTHONPATH، وإلا
	// المفسّر يعدي الفحص ويفشل في المسبار.
	cmd.Env = env
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("مسبار الواجهة فشل بمفسّر %s: %v", ch.Path, err)
	}
	var info nativeQuickAskInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		t.Fatalf("مسبار الواجهة رجّع كلام مش مفهوم: %v (%s)", err, string(raw))
	}
	return info
}

// TestProbePythonResolution: اختيار المفسّر — الحالات اللي كسرت ويندوز.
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
	okAll := func(string, []string) probeRun { return probeRun{OK: true} }
	bad := func(string, []string) probeRun { return probeRun{Reason: "exit status 9009"} }

	// 1) ZAYNOX_PYTHON متظبط وشغال: بيتاخد الأول حتى لو python3 موجود
	ch := resolveProbePython(env(map[string]string{"ZAYNOX_PYTHON": "/opt/py/bin/python"}),
		look(map[string]string{"python3": "/usr/bin/python3"}), okAll)
	if ch.Path != "/opt/py/bin/python" {
		t.Errorf("لازم ZAYNOX_PYTHON يتاخد الأول، طلع %q", ch.Path)
	}

	// 2) ZAYNOX_PYTHON متظبط بس مش شغال: بينزل للي بعده
	ch = resolveProbePython(env(map[string]string{"ZAYNOX_PYTHON": "/bad/python"}),
		look(map[string]string{"python3": "/usr/bin/python3"}),
		func(p string, _ []string) probeRun {
			if p == "/usr/bin/python3" {
				return probeRun{OK: true}
			}
			return probeRun{Reason: "boom"}
		})
	if ch.Path != "/usr/bin/python3" {
		t.Errorf("لازم ينزل للمفسّر الشغال، طلع %q (جرّب: %v)", ch.Path, ch.Tried)
	}

	// 3) stubs بتاع ويندوز بس: بيتخطى والنتيجة فاضية (يعني SKIP مش فشل)
	ch = resolveProbePython(env(nil),
		look(map[string]string{
			"python3": `C:\Users\runner\AppData\Local\Microsoft\WindowsApps\python3.exe`,
			"python":  `C:\Users\runner\AppData\Local\Microsoft\WindowsApps\python.exe`,
		}), okAll)
	if ch.Path != "" {
		t.Errorf("stubs بتاع ويندوز لازم تتخطى، طلع %q", ch.Path)
	}
	if len(ch.Rejected) != 0 {
		t.Errorf("stubs مش مفسّر مرفوض، Rejected لازم تفضل فاضية: %v", ch.Rejected)
	}
	if !strings.Contains(strings.Join(ch.Tried, " | "), "stubs") {
		t.Errorf("السبب مش مذكور: %v", ch.Tried)
	}

	// 4) مفيش أي مفسّر: فاضي، والسبب فيه المحاولات
	ch = resolveProbePython(env(nil), look(nil), okAll)
	if ch.Path != "" || len(ch.Rejected) != 0 {
		t.Errorf("من غير أي مفسّر لازم فاضي: %q %v", ch.Path, ch.Rejected)
	}
	if len(ch.Tried) == 0 {
		t.Errorf("لازم تقول جرّبت إيه")
	}

	// 5) مفسّر بيرفض -c import ast بس بيقبل -I: بيتاخد
	ch = resolveProbePython(env(nil), look(map[string]string{"python3": "/hosted/python3"}),
		func(_ string, pre []string) probeRun {
			if len(pre) > 0 && pre[0] == "-I" {
				return probeRun{OK: true}
			}
			return probeRun{Reason: "exit status 1; stderr: Python path configuration"}
		})
	if ch.Path != "/hosted/python3" {
		t.Fatalf("-I لازم يقبل المفسّر، طلع %q (جرّب: %v | %v)", ch.Path, ch.Tried, ch.Rejected)
	}
	if len(ch.Pre) == 0 || ch.Pre[0] != "-I" {
		t.Errorf("الصيغة الناجحة لازم تتحفظ: %v", ch.Pre)
	}

	// 6) مفسّر موجود وكل الصيغ رفضته: Rejected فيها السبب (وده فشل مش SKIP)
	ch = resolveProbePython(env(nil), look(map[string]string{"python3": "/hosted/python3"}), bad)
	if ch.Path != "" {
		t.Errorf("مفسّر بيرمي مابيتاخدش، طلع %q", ch.Path)
	}
	if len(ch.Rejected) != 1 || !strings.Contains(ch.Rejected[0], "9009") {
		t.Errorf("سبب الرفض لازم يتسجل: %v", ch.Rejected)
	}

	// 7) py -3 كمرشح أخير
	ch = resolveProbePython(env(nil), look(map[string]string{"py": `C:\Windows\py.exe`}),
		func(_ string, pre []string) probeRun {
			if len(pre) > 0 && pre[0] == "-3" {
				return probeRun{OK: true}
			}
			return probeRun{Reason: "no version"}
		})
	if ch.Path != `C:\Windows\py.exe` || len(ch.Pre) == 0 || ch.Pre[0] != "-3" {
		t.Errorf("py -3 لازم يكون مرشح: %q %v", ch.Path, ch.Pre)
	}
}
