"""كل open() نصي لازم يحدد encoding='utf-8'، وstdout/stderr بيتحولوا قبل أي طباعة.

من غير ده البرنامج مش بيفتح على ويندوز: الكونسول هناك cp1252، وأول print فيه حرف
عربي بيرمي UnicodeEncodeError ويقتل العملية قبل ما أي نافذة تظهر.
"""
import ast
import os
import sys

HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
fails = []


def text_opens_missing_encoding(path):
    src = open(path, encoding="utf-8").read()
    tree = ast.parse(src, filename=path)
    bad = []
    for node in ast.walk(tree):
        if not isinstance(node, ast.Call):
            continue
        fn = node.func
        name = getattr(fn, "id", None) or getattr(fn, "attr", None)
        if name != "open":
            continue
        mode = None
        if len(node.args) >= 2 and isinstance(node.args[1], ast.Constant):
            mode = node.args[1].value
        for kw in node.keywords:
            if kw.arg == "mode" and isinstance(kw.value, ast.Constant):
                mode = kw.value.value
        has_enc = any(kw.arg == "encoding" for kw in node.keywords)
        text_mode = mode is None or "b" not in str(mode)
        if text_mode and not has_enc:
            bad.append((node.lineno, mode))
    return bad


for root, _dirs, files in os.walk(HERE):
    if os.path.basename(root) == "tests" or "__pycache__" in root:
        continue
    for f in sorted(files):
        if not f.endswith(".py"):
            continue
        p = os.path.join(root, f)
        for line, mode in text_opens_missing_encoding(p):
            fails.append("%s:%d open() نصي من غير encoding (mode=%r)"
                         % (os.path.relpath(p, HERE), line, mode))

main = os.path.join(HERE, "zaynox_native.py")
src = open(main, encoding="utf-8").read()
if 'reconfigure(encoding="utf-8"' not in src and "reconfigure(encoding='utf-8'" not in src:
    fails.append("مفيش reconfigure لـstdout/stderr في zaynox_native.py")
else:
    rec_line = next(i for i, l in enumerate(src.splitlines(), 1) if "reconfigure(" in l)
    first_arabic = None
    for i, l in enumerate(src.splitlines(), 1):
        if any("\u0600" <= ch <= "\u06ff" for ch in l) and ("print(" in l or "logline(" in l):
            first_arabic = i
            break
    if first_arabic is not None and first_arabic < rec_line:
        fails.append("فيه طباعة عربية (سطر %d) قبل الـreconfigure (سطر %d)" % (first_arabic, rec_line))

if fails:
    print("FAIL")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("PASS")
