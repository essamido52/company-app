"""الفلاج الداخلي --audit-in-process: أداة فحص، مش ميزة.

المطلوب: مايشتغلش غير لما يتحدد صراحة، مايظهرش في أي نص للمستخدم، مايغيّرش
التشغيل العادي، وملف النتايج شكله ثابت (JSON) وبره أي حاجة بتاعة المستخدم.
"""
import json
import os
import sys
import tempfile
from pathlib import Path

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = Path(__file__).resolve().parent
NATIVE = HERE.parent
REPO = NATIVE.parent
sys.path.insert(0, str(NATIVE))

from PySide6.QtWidgets import QApplication, QLabel, QLineEdit, QPushButton

import zaynox_native as zn

app = QApplication.instance() or QApplication(sys.argv[:1])
fails = []

# 1) التشغيل العادي ما بيحمّلش موديول الفحص خالص
if "zaynox_audit" in sys.modules:
    fails.append("zaynox_audit اتحمّل من غير ما الفلاج يتحدد")

# 2) الفلاج مش في أي نص بيوصل للمستخدم (عنوان، زرار، أو placeholder)
w = zn.MainWindow()
w.apply_theme("نهار Day")
for _ in range(6):
    app.processEvents()
texts = [x.text() for x in w.findChildren(QLabel)]
texts += [b.text() for b in w.findChildren(QPushButton)]
texts += [e.placeholderText() for e in w.findChildren(QLineEdit)]
texts += [e.toolTip() for e in w.findChildren(QLineEdit)]
for t in texts:
    if "--audit-in-process" in (t or ""):
        fails.append("الفلاج ظاهر في نص للمستخدم: %r" % (t[:60],))
w.close()

src = (NATIVE / "zaynox_native.py").read_text(encoding="utf-8")
if src.count('"--audit-in-process"') != 1:
    fails.append("الفلاج مذكور %d مرة في النافذة؛ لازم مكان واحد بس (فرع الإقلاع)"
                 % src.count('"--audit-in-process"'))

# 3) الموديول بيتحمّل بس لما نطلبه، ووظايفه الأساسية سليمة
import zaynox_audit as za

if za.FLAG != "--audit-in-process":
    fails.append("اسم الفلاج في الموديول %r" % (za.FLAG,))
port = za.free_port()
if not (1024 < port < 65536):
    fails.append("free_port رجّع %r" % (port,))
if not za._has(["--audit-in-process", "--audit-keep"], "--audit-keep"):
    fails.append("_has مش شايفة الفلاج")
if za._arg(["--audit-out", "/tmp/x.json"], "--audit-out") != "/tmp/x.json":
    fails.append("_arg مش بتقرا القيمة")
if za._arg(["--audit-out"], "--audit-out", "d") != "d":
    fails.append("_arg مش بترجع الافتراضي")

# 4) home الفحص دايمًا منفصل عن home المستخدم
r = za.Runner(zn, app, ["--audit-in-process", "--audit-keep",
                        "--audit-out", os.path.join(tempfile.gettempdir(), "zaynox-audit-shape.json")], "")
if os.path.abspath(r.home) == os.path.abspath(za.default_home()):
    fails.append("home الفحص هو نفسه home المستخدم: %r" % (r.home,))
if not os.path.isdir(r.home):
    fails.append("home الفحص مش موجود: %r" % (r.home,))

# 5) ملف النتايج: JSON منفصل، شكل ثابت، وبيتكتب حتى لو فيه صف فاشل
r.add("coverage", "V/test", "صف ناجح", True, "")
r.add("regression", "Q186/test", "صف فاشل", False, "سبب")
ok = r.write()
data = {}
try:
    data = json.loads(Path(r.out).read_text(encoding="utf-8"))
except Exception as e:
    fails.append("ملف النتايج مش JSON صالح: %s" % e)
if not ok:
    fails.append("write() رجّعت False")
for k in ("tool", "format", "started_at", "exe", "frozen", "home", "rows", "pass", "fail", "total"):
    if k not in data:
        fails.append("مفتاح ناقص في ملف النتايج: %s" % k)
if data.get("pass") != 1 or data.get("fail") != 1 or data.get("total") != 2:
    fails.append("الأرقام غلط: %r/%r/%r" % (data.get("pass"), data.get("fail"), data.get("total")))
if [x["id"] for x in data.get("rows") or []] != ["V/test", "Q186/test"]:
    fails.append("الصفوف في الملف مش زي ما اتسجلت")
if not str(data.get("out", "")) and not os.path.exists(r.out):
    fails.append("الملف مش موجود على القرص")
r.cleanup()
import shutil
shutil.rmtree(r.tmp, ignore_errors=True)

# 6) وصفة البناء لازم تنقل موديول الفحص جوه الباندل، وإلا الفلاج يفشل في الـexe
ps1 = (REPO / "src" / "scripts" / "build-native-windows.ps1").read_text(encoding="utf-8")
if "zaynox_audit.py" not in ps1:
    fails.append("build-native-windows.ps1 مش بينقل zaynox_audit.py جوه الباندل")

if fails:
    print("فشل:")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("ناجح: الفلاج داخلي، التشغيل العادي ما بيتغيّرش، وملف النتايج شكله ثابت")
