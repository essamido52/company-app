"""الإقلاع لازم يشوف التسليم قبل أي محرك، وقبل أي بورت بديل.

على الأرتيفاكت الحقيقي: المحرك قفل نفسه rc=0 بعد ما سلّم التبديل، والنافذة كانت
جوه فحص الإقلاع، فشافت «engine exited early» وفتحت محرك جديد على 8788 وكملت
عادي. المساعد فضل مستني نافذة مش ناوية تقفل، والعدّاد «exiting for the swap» = 0.
"""
import importlib.util
import os
import sys
import tempfile
import time

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")

spec = importlib.util.spec_from_file_location("zaynox_native", SRC)
zn = importlib.util.module_from_spec(spec)
sys.modules["zaynox_native"] = zn
spec.loader.exec_module(zn)

fails = []
tmp = tempfile.mkdtemp()
zn.LOGPATH = os.path.join(tmp, "native.log")
zn.install_dir = lambda: os.path.join(tmp, "Zaynox")
lock = zn.swap_lock_path()
fake_bin = os.path.join(tmp, "zaynox-backend.exe")
open(fake_bin, "w").write("x")

real = {
    "popen": zn.subprocess.Popen,
    "api": zn.api,
    "exit": zn.exit_for_swap,
    "alive": zn.swap_helper_alive,
    "handed": zn.swap_handed_off,
}
calls = {"exit": 0, "popen": 0}


class FakeProc:
    returncode = 0

    def poll(self):
        return 0

    def terminate(self):
        pass


def fake_popen(*a, **k):
    calls["popen"] += 1
    return FakeProc()


zn.subprocess.Popen = fake_popen
zn.api = lambda path, payload=None, timeout=None, port=None: None
zn.exit_for_swap = lambda: calls.__setitem__("exit", calls["exit"] + 1)
zn.swap_helper_alive = lambda: True

# (أ) قفل حديث + مساعد حي: خروج قبل أي محرك، ومفيش أي port fallback
open(lock, "w").write("1 Mon")
zn.swap_handed_off = real["handed"]
zn.backend_start_sync(fake_bin, "8787")
if calls["exit"] != 1:
    fails.append("الإقلاع بقفل حديث ومساعد حي ماخرجش")
if calls["popen"] != 0:
    fails.append("اتفتح محرك قبل ما الإقلاع يشوف التسليم (%d مرة)" % calls["popen"])

# (ب) المحرك قفل rc=0 وسط تبديل: خروج، مش محرك جديد على بورت تاني
calls["exit"] = calls["popen"] = 0
seq = {"n": 0}


def handed_after_first():
    seq["n"] += 1
    return seq["n"] > 1


zn.swap_handed_off = handed_after_first
zn.backend_start_sync(fake_bin, "8787")
if calls["exit"] != 1:
    fails.append("«engine exited early rc=0» وسط تبديل ماخرجش")
if calls["popen"] != 1:
    fails.append("بعد خروج المحرك اتجرب بورت تاني بدل الخروج (popen=%d)" % calls["popen"])

# (ج) قفل قديم: سلوك الإقلاع العادي زي ما هو، مفيش خروج
calls["exit"] = calls["popen"] = 0
zn.swap_handed_off = real["handed"]
open(lock, "w").write("1 Mon")
old = time.time() - 600
os.utime(lock, (old, old))
zn.backend_start_sync(fake_bin, "8787")
if calls["exit"]:
    fails.append("قفل قديم خلّى الإقلاع يخرج زي التسليمة")
if calls["popen"] < 2:
    fails.append("الإقلاع العادي ماجربش بورت تاني بعد خروج المحرك (popen=%d)" % calls["popen"])

# (هـ) المساعد شغّل النسخة الجديدة عشان يفحصها: علامة الفحص بتوقف فحص التسليم،
# والعلامة بتتشال من البيئة فمايفضلش أثرها على النسخة اللي بتكمل شغالة
calls["exit"] = calls["popen"] = 0
zn.swap_handed_off = real["handed"]
open(lock, "w").write("1 Mon")
zn.api = lambda path, payload=None, timeout=None, port=None: {"version": "9.9.9"}
os.environ["ZAYNOX_SWAP_PROBE"] = "1"
r = zn.backend_start_sync(fake_bin, "8787")
if calls["exit"]:
    fails.append("نسخة الفحص خرجت زي التسليمة رغم علامة الفحص")
if not (r or {}).get("ok"):
    fails.append("نسخة الفحص ماقامتش: %r" % (r,))
if "ZAYNOX_SWAP_PROBE" in os.environ:
    fails.append("علامة الفحص فضلت في البيئة، فالنسخة اللي بتكمل تبقى في وضع الفحص")
# والنسخة دي بقت في وضع الفحص: مش هتحدّث نفسها، والـengine بياخد علم يمنع التحديث التلقائي
if not zn.SWAP_PROBE:
    fails.append("نسخة الفحص ماعلنتش وضع الفحص بعد الإقلاع")
# وبعد ما الفحص يخلص (المساعد يمسح القفل) الوضع بيرجع عادي، والخروج بيرجع شغال
zn.SWAP_PROBE = False
calls["exit"] = calls["popen"] = 0
zn.backend_start_sync(fake_bin, "8787")
if calls["exit"] != 1:
    fails.append("بعد استهلاك علامة الفحص مفيش خروج زي التسليمة")

zn.subprocess.Popen = real["popen"]
zn.api = real["api"]
zn.exit_for_swap = real["exit"]
zn.swap_helper_alive = real["alive"]
zn.swap_handed_off = real["handed"]

if fails:
    for f in fails:
        print("FAIL:", f)
    raise SystemExit(1)
print("ok: الإقلاع بيسلّم قبل أي محرك، وخروج المحرك وسط تبديل مش عطل، ونسخة الفحص مابتخرجش")
