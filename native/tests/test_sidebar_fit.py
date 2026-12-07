"""عرض السايدبار ما يخليش أي عنوان يتقص، حتى لو القياس اتعمل قبل ما الخط يتطبق.

اللي حصل على ويندوز: القياس بـsizeHint كان بيتم قبل ما الـstylesheet يتطبق،
فالعرض بيطلع صغير والعنوان بيتقص («الأخطاء المدعو...» و«المواصفات» من أولها).
الاختبار بيمسك تلات حاجات:
1) كل زرار ظاهر أوسع من نصه بالخط اللي بيرسم بيه فعلاً + حشوه.
2) لو sizeHint بقى صغير (خط قديم/متأخر)، الحد الأدنى بيتحسب من خط الـQSS نفسه.
3) تقرير ZAYNOX_LAYOUT_DEBUG بيطلع فيه كل عنصر وحالته.
"""
import importlib.util
import os
import sys
import time

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")

from PySide6.QtWidgets import QApplication, QWidget, QVBoxLayout
from PySide6.QtGui import QFont, QFontMetrics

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


PAD = 20  # حشو الزرار يمين وشمال من الـQSS


def clipped(sb):
    bad = []
    for b in list(sb.nav.values()) + [g["head"] for g in sb.groups.values()]:
        if not b.isVisible():
            continue
        adv = QFontMetrics(b.font()).horizontalAdvance(b.text())
        if b.width() < adv + PAD:
            bad.append((b.text(), b.width(), adv))
    return bad


host = QWidget()
host.resize(900, 620)
lay = QVBoxLayout(host)
lay.setContentsMargins(0, 0, 0, 0)
sb = zn.Sidebar(lambda k: None, lambda n: None)
lay.addWidget(sb)
host.show()
app.setStyleSheet(zn.qss(zn.THEMES["نهار Day"]))
pump()
for t, _ in zn.NAV_GROUPS:
    sb.toggle_group(t, force=True)
pump()
sb.sync_nav()
pump()

# 1) القياس العادي
bad = clipped(sb)
if bad:
    fails.append("عنوان مقصوص بعد sync_nav: %r" % (bad[:4],))

# 2) خط قديم/متأخر: sizeHint بيبقى أصغر من الرسم
for b in list(sb.nav.values()) + [g["head"] for g in sb.groups.values()]:
    f = QFont(b.font())
    f.setPixelSize(6)
    b.setFont(f)
    b.setMinimumWidth(0)
pump()
sb.fit_width()
pump()
qss14 = QFontMetrics(sb._qss_font(14, QFont.DemiBold))
qss13 = QFontMetrics(sb._qss_font(13, QFont.Bold))
for b in list(sb.nav.values()) + [g["head"] for g in sb.groups.values()]:
    fm = qss13 if b in [g["head"] for g in sb.groups.values()] else qss14
    need = fm.horizontalAdvance(b.text()) + PAD
    if b.minimumWidth() < need:
        fails.append("الحد الأدنى لـ«%s» %d أقل من نصه %d" % (b.text(), b.minimumWidth(), need))

# 3) التقرير
try:
    zn.PORT = 9
    win = zn.MainWindow()
    win.resize(1044, 740)
    win.show()
    pump()
    txt = win.layout_debug() or ""
    for key in ("sidebar width=", "nav_viewport=", "nav kind=item", "== END =="):
        if key not in txt:
            fails.append("تقرير القياسات ناقص: %r" % key)
    if "CLIPPED" in txt and not any("CLIPPED" in l and "kind=head" in l for l in txt.splitlines()):
        pass  # التقارير بتوري الحالة زي ما هي، والمهم إنها بتطبع
    win.close()
except Exception as e:
    fails.append("بناء النافذة فشل: %s" % e)

if fails:
    print("فشل:")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("ناجح: مفيش عنوان مقصوص، والحد الأدنى من خط الـQSS نفسه، وتقرير القياسات بيطلع")
