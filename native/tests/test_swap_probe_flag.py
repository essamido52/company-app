"""علامة نسخة الفحص: دورة التحديث لازم تخلص من غير استثناء، والعلامة تتقري من مكان واحد.

اللي حصل في z116: `_apply_refresh` كتبت `SWAP_PROBE = False` من غير `global`،
فبايثون اعتبرها متغير محلي، وأول قراءة قبلها رمت UnboundLocalError في كل دورة
تحديث. الاختبار بيمسك تلات حاجات:

1) الاسم مقفول على دالتين بس (swap_probe_active / set_swap_probe): أي دالة تانية
   بتلمسه مباشرة بتفشل الاختبار، فالشكل ده من الغلط مايتكررش.
2) دورة refresh كاملة على نافذة حقيقية: من غير استثناء، والعلامة بتتقري صح،
   وبتنطفي لما المساعد يمسح القفل.
3) حارس نسخة الفحص لسه شغال: upd_apply مش بتنادي /api/update/apply.
"""
import ast
import importlib.util
import os
import sys
import tempfile
import time

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")

from PySide6.QtWidgets import QApplication

app = QApplication.instance() or QApplication(sys.argv[:1])
spec = importlib.util.spec_from_file_location("zaynox_native", SRC)
zn = importlib.util.module_from_spec(spec)
sys.modules["zaynox_native"] = zn
spec.loader.exec_module(zn)

fails = []

# ---------------------------------------------------------------- 1) الحارس الساكن
ALLOWED = {"swap_probe_active", "set_swap_probe"}
tree = ast.parse(open(SRC, encoding="utf-8").read())
for node in ast.walk(tree):
    if not isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef)):
        continue
    declared_global = set()
    for s in ast.walk(node):
        if isinstance(s, ast.Global):
            declared_global.update(s.names)
    assigns = []
    for s in ast.walk(node):
        targets = []
        if isinstance(s, ast.Assign):
            targets = s.targets
        elif isinstance(s, (ast.AugAssign, ast.AnnAssign)):
            targets = [s.target]
        for t in targets:
            if isinstance(t, ast.Name) and t.id == "SWAP_PROBE":
                assigns.append(s.lineno)
    if assigns and "SWAP_PROBE" not in declared_global:
        fails.append("دالة %s بتكتب SWAP_PROBE من غير global (سطر %s) — هترمي UnboundLocalError"
                     % (node.name, assigns[0]))
    if node.name not in ALLOWED:
        for s in ast.walk(node):
            if isinstance(s, ast.Name) and s.id == "SWAP_PROBE":
                fails.append("دالة %s بتلمس SWAP_PROBE مباشرة (سطر %d) — استخدم swap_probe_active/set_swap_probe"
                             % (node.name, s.lineno))
                break

# ونفس الشكل في أي اسم تاني: دالة بتكتب اسم موجود على مستوى الموديول من غير global
# وبتقراه قبل ما تكتبه = UnboundLocalError مستني يحصل.
module_names = set()
for n in tree.body:
    if isinstance(n, (ast.Assign, ast.AnnAssign)):
        targets = n.targets if isinstance(n, ast.Assign) else [n.target]
        for t in targets:
            if isinstance(t, ast.Name):
                module_names.add(t.id)
    elif isinstance(n, (ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef)):
        module_names.add(n.name)
    elif isinstance(n, (ast.Import, ast.ImportFrom)):
        for a in n.names:
            module_names.add((a.asname or a.name).split(".")[0])

for fn in [n for n in ast.walk(tree) if isinstance(n, (ast.FunctionDef, ast.AsyncFunctionDef))]:
    declared = set()
    for s in ast.walk(fn):
        if isinstance(s, ast.Global):
            declared.update(s.names)
    params = set(a.arg for a in fn.args.args + fn.args.kwonlyargs)
    first_assign = {}
    for s in ast.walk(fn):
        targets = []
        if isinstance(s, ast.Assign):
            targets = s.targets
        elif isinstance(s, (ast.AugAssign, ast.AnnAssign)):
            targets = [s.target]
        for t in targets:
            if isinstance(t, ast.Name):
                first_assign.setdefault(t.id, s.lineno)
    for name, lineno in first_assign.items():
        if name not in module_names or name in declared or name in params:
            continue
        reads = [s.lineno for s in ast.walk(fn)
                 if isinstance(s, ast.Name) and s.id == name and isinstance(s.ctx, ast.Load)]
        if reads and min(reads) < lineno:
            fails.append("دالة %s بتقرا %s قبل ما تكتبه من غير global (سطر %d) — UnboundLocalError"
                         % (fn.name, name, min(reads)))

# ------------------------------------------------------------------- 2) دورة كاملة
tmp = tempfile.mkdtemp()
zn.LOGPATH = os.path.join(tmp, "zaynox-native.log")
zn.install_dir = lambda: os.path.join(tmp, "Zaynox")
lock = zn.swap_lock_path()

api_calls = []
zn.api = lambda path, *a, **k: (api_calls.append(path), None)[1]

w = zn.MainWindow()
w._fetch = lambda proj: {"v": None, "projects": []}


def cycle():
    """دورة تحديث واحدة كاملة (refresh -> _apply_refresh) من غير شبكة."""
    w._last_refresh_sig = None
    api_calls.clear()
    w.refresh(sync=True)


def logtext():
    try:
        return open(zn.LOGPATH, encoding="utf-8").read()
    except FileNotFoundError:
        return ""


# أ) نسخة فحص والقفل لسه موجود (المساعد لسه بيفحص): مفيش خروج ومفيش إطفاء
zn.set_swap_probe(True)
open(lock, "w").write("1234 Mon")
exits = []
zn.exit_for_swap = lambda: exits.append(1)
zn.swap_helper_alive = lambda: True
try:
    cycle()
except Exception as e:
    fails.append("دورة التحديث في وضع الفحص رمت استثناء: %s: %s" % (type(e).__name__, e))
if not zn.swap_probe_active():
    fails.append("العلامة اتفصلت والقفل لسه موجود (الفحص لسه شغال)")
if exits:
    fails.append("نسخة الفحص خرجت وهي بتتفحص")

# ب) المساعد مسح القفل: الفحص خلص، النسخة دي بقت الحية، والعلامة بتنطفي
os.remove(lock)
try:
    cycle()
except Exception as e:
    fails.append("دورة التحديث بعد الفحص رمت استثناء: %s: %s" % (type(e).__name__, e))
if zn.swap_probe_active():
    fails.append("العلامة فضلت مفتوحة بعد ما المساعد مسح القفل")
if "swap probe finished" not in logtext():
    fails.append("مفيش سطر إن الفحص خلص في اللوج")

# ج) نسخة عادية، قفل حديث، والمساعد ميت: مفيش خروج، ورسالة مرة واحدة
open(lock, "w").write("1234 Mon")
zn.swap_helper_alive = lambda: False
exits.clear()
try:
    cycle()
    cycle()
except Exception as e:
    fails.append("دورة التحديث مع قفل بلا مساعد رمت استثناء: %s: %s" % (type(e).__name__, e))
if exits:
    fails.append("النافذة خرجت على قفل مساعد ميت")
if "التبديل وقف" not in w.sett.updMsg.text():
    fails.append("رسالة التبديل الواقف مش ظاهرة: %r" % w.sett.updMsg.text())
if logtext().count("swap lock is fresh but no swap helper is running") != 1:
    fails.append("سطر التبديل الواقف اتكتب أكتر من مرة")

# د) نسخة عادية، قفل حديث، ومساعد حي: خروج حقيقي (السلوك القديم مااتغيرش)
zn.swap_helper_alive = lambda: True
exits.clear()
try:
    cycle()
except Exception as e:
    fails.append("دورة التحديث عند التسليمة رمت استثناء: %s: %s" % (type(e).__name__, e))
if len(exits) != 1:
    fails.append("التسليمة ماعملتش خروج: %r" % (exits,))
try:
    os.remove(lock)
except FileNotFoundError:
    pass

# ------------------------------------- 3) حارس نسخة الفحص في زر التثبيت لسه شغال
zn.set_swap_probe(True)
api_calls.clear()
try:
    w.upd_apply()
except Exception as e:
    fails.append("upd_apply في وضع الفحص رمت استثناء: %s: %s" % (type(e).__name__, e))
if "/api/update/apply" in api_calls:
    fails.append("نسخة الفحص نادت /api/update/apply")
if "فحص التبديل" not in w.sett.updState.text():
    fails.append("رسالة الرفض مش ظاهرة: %r" % w.sett.updState.text())
zn.set_swap_probe(False)

if fails:
    for f in fails:
        print("FAIL:", f)
    raise SystemExit(1)
print("ok: علامة الفحص من مكان واحد، دورة التحديث بتخلص، والحارس شغال")
