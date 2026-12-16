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

// nativeQuickAsk: بيشغّل مسبار البايثون على ملف الواجهة ويرجّع اللي لقاه.
func nativeQuickAsk(t *testing.T) nativeQuickAskInfo {
	t.Helper()
	path := filepath.Join("..", "..", "native", "zaynox_native.py")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("مش لاقي ملف الواجهة %s: %v", path, err)
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		if py, err = exec.LookPath("python"); err != nil {
			t.Skip("مفيش بايثون على الجهاز ده، ومسبار الواجهة محتاجه")
		}
	}
	raw, err := exec.Command(py, "-c", nativeQuickAskProbe, path).Output()
	if err != nil {
		t.Fatalf("مسبار الواجهة فشل: %v", err)
	}
	var info nativeQuickAskInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		t.Fatalf("مسبار الواجهة رجّع كلام مش مفهوم: %v (%s)", err, string(raw))
	}
	return info
}
