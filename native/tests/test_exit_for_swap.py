"""النافذة لازم تخرج خروج حقيقي لما تسلّم التبديل، مش تقفل بالعرض وتفضل عايشة.

اللي حصل على الأرتيفاكت: المحرك قفل، والمساعد قعد 60 ثانية مستني النافذة،
والنافذة عايشة. الاختبار بيمسك:
1) القفل الحديث = تسليمة شغالة (وقفل قديم أو مش موجود = مش تسليمة).
2) exit_for_swap بيسجّل سطر وبينادي خروج صريح للعملية، مش إخفاء للنافذة.
3) زر التثبيت لما مفيش رد من المحرك (لأنه قفل نفسه) بيعتبر ده تسليم ويخرج.
"""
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
tmp = tempfile.mkdtemp()
zn.LOGPATH = os.path.join(tmp, "zaynox-native.log")
zn.install_dir = lambda: os.path.join(tmp, "Zaynox")
lock = zn.swap_lock_path()

# 1) القفل
if zn.swap_handed_off():
    fails.append("قفل مش موجود اتحسب تسليمة")
open(lock, "w").write("1234 Mon")
if not zn.swap_handed_off():
    fails.append("قفل جديد ماتحسبش تسليمة")
old = time.time() - 600
os.utime(lock, (old, old))
if zn.swap_handed_off():
    fails.append("قفل قديم (10 دقايق) اتحسب تسليمة وهو ميت")
open(lock, "w").write("1234 Mon")

# 2) الخروج الفعلي
calls = []
real_exit = zn.HARD_EXIT
zn.HARD_EXIT = lambda code: calls.append(code)
zn.exit_for_swap()
zn.HARD_EXIT = real_exit
if calls != [zn.SWAP_EXIT_CODE]:
    fails.append("مفيش خروج صريح للعملية بكود التبديل: %r" % (calls,))
if zn.SWAP_EXIT_CODE == 0:
    fails.append("كود خروج التبديل لازم يبقى غير صفري، مش 0 زي أي نجاح")
log = open(zn.LOGPATH, encoding="utf-8").read()
if "exiting for the swap (real handoff" not in log:
    fails.append("سطر الخروج مش في اللوج: %r" % log[-200:])

# 3) زر التثبيت: مفيش رد من المحرك + المساعد عايش فعلًا = تسليم، مش خطأ
w = zn.MainWindow()
exits = []
real_exit_fn = zn.exit_for_swap
real_alive = zn.swap_helper_alive
zn.exit_for_swap = lambda: exits.append(1)
zn.api = lambda path, payload=None, timeout=None: None
zn.swap_helper_alive = lambda: True
open(lock, "w").write("1234 Mon")
w.upd_apply()
if len(exits) != 1:
    fails.append("الدوسة على التثبيت لما المحرك قفل ماقفلتش النافذة")
if "خطأ" in w.sett.updState.text():
    fails.append("التسليم اتعرض كخطأ على الشاشة: %r" % w.sett.updState.text())

# 3b) قفل حديث ومفيش مساعد حي: مفيش خروج، ورسالة بتقول الحقيقة
exits[:] = []
zn.swap_helper_alive = lambda: False
open(lock, "w").write("1234 Mon")
w.upd_apply()
if exits:
    fails.append("النافذة خرجت على قفل حديث ومفيش مساعد شغال — البرنامج كان هيختفي")
if "مساعد التبديل مش شغال" not in w.sett.updState.text():
    fails.append("مفيش رسالة بتقول إن المساعد مش شغال: %r" % w.sett.updState.text())
zn.swap_helper_alive = real_alive

# وقفل ميت: ده فعلًا خطأ، ومش بنخرج
exits[:] = []
old = time.time() - 600
os.utime(lock, (old, old))
w.upd_apply()
if exits:
    fails.append("قفل ميت خلّى النافذة تخرج زي التسليمة")
if "خطأ" not in w.sett.updState.text():
    fails.append("فشل حقيقي مظهرش كخطأ: %r" % w.sett.updState.text())
zn.exit_for_swap = real_exit_fn

# 4) القفل كمان بيتشاف في التحديث الدوري (التحديث التلقائي مش النافذة اللي طلبته)
src = open(SRC, encoding="utf-8").read()
MARK = "if not shot_mode() and not swap_probe_active() and not online and swap_handed_off():"
if MARK not in src:
    fails.append("التحديث الدوري مش بيشوف التسليمة، فالتحديث التلقائي هيفضل معلّق")
# ونسخة الفحص نفسها مابتخرجش على القفل: القفل بيفضل موجود طول فحص الصحة
if "if swap_probe_active() and not swap_handed_off():" not in src:
    fails.append("نسخة الفحص مش بتتخطى الخروج على القفل، فهتختفي وهي بتتفحص")
# والخروج في التحديث الدوري كمان بيتأكد إن المساعد عايش قبل ما النافذة تخرج
tail = src.split(MARK, 1)[1][:200]
if "swap_helper_alive()" not in tail:
    fails.append("التحديث الدوري بيخرج على القفل من غير ما يتأكد إن المساعد عايش")

if fails:
    for f in fails:
        print("FAIL:", f)
    raise SystemExit(1)
print("ok: النافذة بتخرج خروج حقيقي عند التسليم، والقفل الميت مش تسليمة")
