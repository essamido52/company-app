"""حارس: ممنوع نداء شبكة بطيء على خيط الواجهة من غير أثر فوري.

القاعدة اللي اتكسرت أربع مرات (فعّل، اضغط القديم، احفظ وافحص، وربما غيرهم):
الهاندلر بينادي المحرك على خيط الواجهة، فالمستخدم بيدوس ومفيش أي حاجة بتحصل
لثواني. الإصلاح الصح إن النداء يبقى جوه `_bg_run` (أو خيط) والأثر يظهر فورًا.

الاختبار بيفشل لو:
1) هاندلر بينادي مسار بطيء على خيط الواجهة ومش في قائمة المسموح المؤقت.
2) فيه اسم في قائمة المسموح بقى مش مخالف (يعني اتصلح ومحدش شاله) — عشان القايمة تصغر.
3) واحد من الهاندلرات اللي اتصلحت رجع لشكل النداء المباشر أو شال سطر الحالة.
"""
import ast
import io
import os

HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")
src = io.open(SRC, encoding="utf-8").read()
tree = ast.parse(src)

# مسارات بتاخد وقت حقيقي (قياس: /api/store/pack 5.6 ثانية على 400 ميجا،
# /api/update/check ثواني، /api/github/export و/api/skills/import أطول).
SLOW = {
    "/api/update/check", "/api/update/apply", "/api/update/rollback",
    "/api/store/pack", "/api/store/export",
    "/api/skills/toggle", "/api/skills/import",
    "/api/github/export", "/api/github/import",
    "/api/chat/send", "/api/chat/stream",
    "/api/account/add", "/api/models/probe", "/api/discover/free-models",
    "/api/rules/set", "/api/spec/approve", "/api/plan/generate",
    "/api/ab/run", "/api/linux/install",
}

# اللي اتصلح في z118/z120: لازم يفضل على _bg_run ومعاه سطر حالة.
CONVERTED = {
    "MainWindow.upd_save", "MainWindow.save_rules", "MainWindow.spec_approve",
    "MainWindow.spec_plan", "MainWindow.github_export", "MainWindow.account_add",
    "MainWindow.store_pack", "MainWindow.skills_toggle",
}

# مسموح مؤقتًا: هاندلرات لسه بتنادي على خيط الواجهة. القايمة دي المفروض تصغر،
# وأي اسم فيها بقى مخالف بيخلي الاختبار يفشل عشان يتشال.
KNOWN_SYNC = {
    # دورة التحديث الدورية نفسها (مش زرار): بتقرا كذا مسار على خيط الواجهة.
    # 170: _apply_refresh اتشال من هنا — النداءات كلها اتنقلت لـ_fetch على خيط الشغل.
    "MainWindow._fetch",
    # هاندلرات لسه على الشكل القديم — الخطوة الجاية، وكل واحد ليه قياسه.
    "MainWindow.discover_free",
    "MainWindow.github_import",
    "MainWindow.linux_install",
    "MainWindow.run_ab",
    "MainWindow.skills_import",
    "MainWindow.store_export",
    "MainWindow.upd_apply",
    "MainWindow.upd_rollback",
}

fails = []
methods = {}
for cls in [c for c in tree.body if isinstance(c, ast.ClassDef)]:
    for fn in cls.body:
        if not isinstance(fn, (ast.FunctionDef, ast.AsyncFunctionDef)):
            continue
        key = "%s.%s" % (cls.name, fn.name)
        methods[key] = fn

violations = {}
for key, fn in methods.items():
    inside_callable = set()
    for sub in ast.walk(fn):
        if isinstance(sub, (ast.FunctionDef, ast.AsyncFunctionDef, ast.Lambda)) and sub is not fn:
            for c in ast.walk(sub):
                if isinstance(c, ast.Call):
                    inside_callable.add(c.lineno)
    for c in ast.walk(fn):
        if not isinstance(c, ast.Call):
            continue
        nm = getattr(c.func, "attr", getattr(c.func, "id", ""))
        if nm not in ("api", "api_text") or not c.args:
            continue
        if not isinstance(c.args[0], ast.Constant) or not isinstance(c.args[0].value, str):
            continue
        if c.args[0].value in SLOW and c.lineno not in inside_callable:
            violations.setdefault(key, []).append((c.args[0].value, c.lineno))

for key in sorted(violations):
    if key not in KNOWN_SYNC:
        for path, ln in violations[key]:
            fails.append("%s بينادي %s على خيط الواجهة (سطر %d) — لازم _bg_run" % (key, path, ln))
for key in sorted(KNOWN_SYNC):
    if key not in violations:
        fails.append("%s بقى مش مخالف، شيله من KNOWN_SYNC" % key)

src_of = {}
for key in CONVERTED:
    fn = methods.get(key)
    if fn is None:
        fails.append("الهاندلر %s مش موجود" % key)
        continue
    seg = ast.get_source_segment(src, fn) or ""
    if "_bg_run" not in seg and "threading.Thread" not in seg:
        fails.append("%s رجع لنداء مباشر من غير _bg_run" % key)
    if "busy=" not in seg and "…" not in seg:
        fails.append("%s من غير سطر حالة فوري" % key)


# ---------------------------------------------------------------------------
# شرط عقد «الأثر الظاهر»: سطر الحالة لازم يكون QLabel ظاهر، ومخزّن على الصفحة
# بحيث render يرجّعه، مش كتابة على لابل ممكن يتشال مع إعادة الرسم.
if "def keep_status(" not in src:
    fails.append("مفيش keep_status: سطر الحالة لازم يتخزن على الصفحة مش على اللابل")

apply_fn = methods.get("MainWindow._apply_refresh")
apply_src = (ast.get_source_segment(src, apply_fn) or "") if apply_fn else ""
if "keep_status(" not in apply_src:
    fails.append("_apply_refresh مابيرجّعش سطر الحالة بعد إعادة الرسم")
for page_attr in ('self.rules', 'self.spec', 'self.models', 'self.sett', 'self.ops', 'self.res'):
    if page_attr not in apply_src:
        fails.append("_apply_refresh مابيرجّعش حالة %s" % page_attr)

# سطر الحالة لازم يبقى في QLabel (اللقطة بتقيس QLabel/QTextEdit بس)
labels = set()
for node in ast.walk(tree):
    if isinstance(node, ast.Assign) and isinstance(node.value, ast.Call):
        fn = getattr(node.value.func, "id", "")
        if fn in ("QLabel", "QTextEdit", "QPlainTextEdit"):
            for t in node.targets:
                if isinstance(t, ast.Attribute):
                    labels.add(t.attr)
for need in ("msg", "actMsg", "addMsg", "updMsg", "ghLbl", "skMsg"):
    if need not in labels:
        fails.append("سطر الحالة %s مش QLabel/QTextEdit" % need)

# ممنوع الالتفاف على الخاصية: say=self.page.label.setText
import re as _re
if _re.search(r"say=self\.\w+\.\w+\.setText", src):
    fails.append("فيه say=self.<page>.<label>.setText — لازم يمر على keep_status")

# كل _bg_run فيه busy لازم يكون معاه say، وإلا سطر الحالة مش هيتكتب
for node in ast.walk(tree):
    if isinstance(node, ast.Call):
        fn = getattr(node.func, "attr", "")
        if fn != "_bg_run":
            continue
        kws = {k.arg for k in node.keywords}
        if "busy" in kws and "say" not in kws:
            fails.append("_bg_run بسطر حالة من غير say (سطر %d)" % node.lineno)

if fails:
    for f in fails:
        print("FAIL:", f)
    raise SystemExit(1)
print("ok: مفيش نداء بطيء جديد على خيط الواجهة، والهاندلرات المتصلحة لسه على _bg_run")
