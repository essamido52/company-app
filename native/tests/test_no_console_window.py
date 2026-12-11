"""163: مفيش عملية بتتشغل من البرنامج تفتح نافذة كونسول على ويندوز.

المستخدم شاف نافذة سودة عنوانها `ping -n 2 127.0.0.1` فوق البرنامج. القاعدة اللي
التست بيثبتها: كل نداء process في native/zaynox_native.py بيمر من popen_hidden أو
run_hidden، والاتنين بيحطوا CREATE_NO_WINDOW على ويندوز. أي نداء مباشر على
subprocess أو os.system بيفشل التست.
"""
import ast
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
NATIVE = os.path.dirname(HERE)
TARGET = os.path.join(NATIVE, "zaynox_native.py")
WRAPPERS = {"popen_hidden", "run_hidden"}
BANNED = {
    "subprocess.Popen", "subprocess.run", "subprocess.call",
    "subprocess.check_output", "subprocess.check_call",
    "os.system", "os.popen", "os.spawnl", "os.spawnv",
}


def dotted(node):
    parts = []
    while isinstance(node, ast.Attribute):
        parts.append(node.attr)
        node = node.value
    if isinstance(node, ast.Name):
        parts.append(node.id)
    return ".".join(reversed(parts))


def enclosing_functions(tree):
    """لكل عقدة: اسم أقرب دالة جواها."""
    owner = {}
    for fn in ast.walk(tree):
        if isinstance(fn, (ast.FunctionDef, ast.AsyncFunctionDef)):
            for node in ast.walk(fn):
                owner.setdefault(id(node), fn.name)
    return owner


def main():
    src = open(TARGET, encoding="utf-8").read()
    tree = ast.parse(src)
    owner = enclosing_functions(tree)
    bad = []
    direct = 0
    wrapped = 0
    for node in ast.walk(tree):
        if not isinstance(node, ast.Call):
            continue
        name = dotted(node.func)
        if name in BANNED:
            direct += 1
            where = owner.get(id(node), "<module>")
            if where not in WRAPPERS:
                bad.append((name, where, getattr(node, "lineno", 0)))
        elif name in WRAPPERS:
            wrapped += 1
    print("نداءات مباشرة على subprocess/os: %d (كلها جوه الـwrapper)" % direct)
    print("نداءات بتمر من الـwrapper: %d" % wrapped)
    if bad:
        print("FAIL: نداء process بره الـwrapper:", bad)
        return 1
    if direct == 0:
        print("FAIL: مفيش أي نداء process خالص، التست مش بيثبت حاجة")
        return 1
    if wrapped < 4:
        print("FAIL: الـwrapper مش مستخدم في النداءات المتوقعة (%d)" % wrapped)
        return 1
    # الفلاج نفسه موجود في الـwrapper
    tree2 = ast.parse(src)
    flag = None
    for node in tree2.body:
        if isinstance(node, ast.Assign) and any(
                isinstance(t, ast.Name) and t.id == "CREATE_NO_WINDOW" for t in node.targets):
            try:
                flag = ast.literal_eval(node.value)
            except Exception:
                flag = None
    if flag != 0x08000000:
        print("FAIL: CREATE_NO_WINDOW مش 0x08000000: %r" % (flag,))
        return 1
    i = src.find("def _hidden_kwargs(")
    if i < 0:
        print("FAIL: مفيش _hidden_kwargs")
        return 1
    body = src[i:i + 900]
    if "creationflags" not in body or "CREATE_NO_WINDOW" not in body:
        print("FAIL: _hidden_kwargs مش بيحط CREATE_NO_WINDOW")
        return 1
    if "STARTF_USESHOWWINDOW" not in body or "wShowWindow" not in body:
        print("FAIL: مفيش SW_HIDE كخط تاني")
        return 1
    print("OK: كل نداء process بيمر من wrapper بيحط CREATE_NO_WINDOW وSW_HIDE")
    return 0


if __name__ == "__main__":
    sys.exit(main())
