"""القايمة 7 صفحات مسطحة: كل صف بيفتح صفحته، وكلهم ظاهرين على 900×620.

كانت القايمة 5 مجموعات بتتفتح وتتقفل، والعيب اللي مسكه الاختبار ده قبل كده إن
الزرار checkable فالمجموعة تفضل مقفولة على طول («الموديلات» و«التشغيل» مش
موجودين لمستخدم جديد). بعد التقسيمة مفيش مجموعات خالص: 7 صفوف ظاهرة من أول لحظة.

الاختبار بيمسك:
1) الدوسة على أي صف بتنادي on_nav بمفتاح الصفحة الصح.
2) السبع صفوف ظاهرين كلهم على 900×620، ومفيش تراكب.
3) صف واحد بس متحدد في الأول، وهو «الرئيسية».
4) مفيش صف نصه مقصوص.
"""
import importlib.util
import itertools
import os
import sys
import time

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")

from PySide6.QtWidgets import QApplication, QWidget, QVBoxLayout, QAbstractButton

app = QApplication.instance() or QApplication(sys.argv[:1])
spec = importlib.util.spec_from_file_location("zaynox_native", SRC)
zn = importlib.util.module_from_spec(spec)
sys.modules["zaynox_native"] = zn
spec.loader.exec_module(zn)

fails = []


def pump(n=6):
    for _ in range(n):
        app.processEvents()
        time.sleep(0.02)


clicked = []
host = QWidget()
host.resize(900, 620)
lay = QVBoxLayout(host)
lay.setContentsMargins(0, 0, 0, 0)
sb = zn.Sidebar(lambda k: clicked.append(k), lambda n: None)
lay.addWidget(sb)
host.show()
pump()
sb.sync_nav()
pump()

keys = [k for k, _lbl in zn.NAV_FLAT]
if len(keys) != 7:
    fails.append("عدد الصفحات في القايمة %d مش 7" % len(keys))

# 3) صف واحد متحدد في الأول (قبل أي دوسة)
checked = [k for k in keys if sb.nav[k].isChecked()]
if checked != ["home"]:
    fails.append("المتحدد في الأول مش «الرئيسية» لوحده: %r" % (checked,))

# 1) كل صف بيفتح صفحته
for key in keys:
    b = sb.nav.get(key)
    if b is None:
        fails.append("%s: مفيش صف" % key)
        continue
    b.click()
    pump(2)
if clicked != keys:
    fails.append("الصفوف مش بتفتح صفحاتها بترتيبها: %r" % (clicked,))

# 2) السبع ظاهرين وجوه النافذة، من غير تراكب
vis = []
for key in keys:
    b = sb.nav[key]
    if not b.isVisible():
        fails.append("%s: الصف مش ظاهر" % key)
        continue
    tl = b.mapTo(sb, b.rect().topLeft())
    if tl.y() < 0 or tl.y() + b.height() > sb.height():
        fails.append("%s: الصف بره حدود السايدبار (y=%d)" % (key, tl.y()))
    vis.append((key, (tl.x(), tl.y(), b.width(), b.height())))
for (n1, a1), (n2, a2) in itertools.combinations(vis, 2):
    ox = min(a1[0] + a1[2], a2[0] + a2[2]) - max(a1[0], a2[0])
    oy = min(a1[1] + a1[3], a2[1] + a2[3]) - max(a1[1], a2[1])
    if ox > 0 and oy > 0:
        fails.append("تراكب بين %s و%s (%dx%d)" % (n1, n2, ox, oy))

# 4) مفيش نص مقصوص
for key in keys:
    b = sb.nav[key]
    need = b.fontMetrics().horizontalAdvance(b.text()) + 24
    if b.width() < need:
        fails.append("%s: النص محتاج %d والزرار عرضه %d" % (key, need, b.width()))

if fails:
    print("FAIL: " + " | ".join(fails))
    sys.exit(1)
print("ok: %d صفحة مسطحة، كل صف بيفتح صفحته، كله ظاهر جوه 900×620، مفيش تراكب ولا قص" % len(keys))
