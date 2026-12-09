"""حافة النافذة: مفيش عنوان مقطوع في السايدبار، ومفيش زرار أو صف بيتقطع تحت.

العيوب دي ظهرت على ويندوز حقيقي (1044×788): «الأخطاء والدروس» و«دليل الميزات»
اتقصّوا في السايدبار، وصف «ابعت» وزرار «ولّد الخطة» وقعوا تحت شريط المهام لأن
النافذة كانت بتفتح 760 + شريط العنوان أطول من الشاشة المتاحة.
"""
import importlib.util
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")

from PySide6.QtCore import Qt
from PySide6.QtWidgets import QApplication, QPushButton

# سقف عرض السايدبار في fit_width. العنوان الأطول من كده بيتحرك أفقي بدل ما يتقص.
CAP = 400  # نفس سقف fit_width بعد ما القايمة بقت 7 صفحات

app = QApplication.instance() or QApplication(sys.argv[:1])
spec = importlib.util.spec_from_file_location("zaynox_native", SRC)
zn = importlib.util.module_from_spec(spec)
sys.modules["zaynox_native"] = zn
spec.loader.exec_module(zn)

fails = []


def check(size):
    w = zn.MainWindow()
    w.resize(*size)
    w.show()
    app.processEvents()
    try:
        w.apply_theme("نهار Day")
    except Exception:
        pass
    app.processEvents()
    for title, _keys in zn.NAV_GROUPS:
        w.sidebar.toggle_group(title, force=True)
    app.processEvents()

    # 1) السايدبار: كل عنوان بيبان كامل، وفيه tooltip بالاسم الكامل
    for key, b in w.sidebar.nav.items():
        need = b.fontMetrics().horizontalAdvance(b.text())
        if b.width() < need + 20:
            fails.append("%dx%d: عنوان مقطوع %r — عرض الزرار %d والنص محتاج %d" % (size[0], size[1], b.text(), b.width(), need))
        if b.toolTip() != b.text():
            fails.append("%dx%d: الزرار %r مالوش tooltip بالاسم الكامل" % (size[0], size[1], b.text()))

    # 2) آخر الصفحة: مفيش عنصر بيتعدّى حد الصفحة
    def inside(page, name, widget, label):
        if widget is None:
            return
        p = widget.mapTo(page, widget.rect().topLeft())
        bottom = p.y() + widget.height()
        if bottom > page.height() + 1:
            fails.append("%dx%d: %s/%s بيقطع تحت — آخره %d وارتفاع الصفحة %d" % (size[0], size[1], name, label, bottom, page.height()))

    # 1ب) خط أعرض (زي خط ويندوز العربي): السايدبار لازم يوسّع نفسه بدل ما يقص.
    # المهم هو عرض الـviewport: لو أي زرار أوسع منه، الحافة اليسرى بتتقص في RTL.
    sb = w.sidebar
    fm = sb.nav["quality"].fontMetrics()
    long_label = "الجودة والأخطاء والدروس"
    while fm.horizontalAdvance(long_label) < 205:  # نص أوسع من السايدبار القديم (216)
        long_label += " و"
    sb.nav["quality"].setText(long_label)
    sb.sync_nav()
    app.processEvents()
    need = sb.nav["quality"].fontMetrics().horizontalAdvance(long_label)
    vp = sb.scroll.viewport().width()
    if vp < need + 20 and sb.scroll.horizontalScrollBarPolicy() != Qt.ScrollBarAsNeeded:
        fails.append("%dx%d: خط أعرض — الـviewport %d والنص محتاج %d (السايدبار %d)" % (size[0], size[1], vp, need, sb.width()))
    if sb.width() > CAP:
        fails.append("%dx%d: السايدبار %d أوسع من السقف %d" % (size[0], size[1], sb.width(), CAP))
    # عنوان أطول من السقف: العرض يوقف عند السقف، الاسم الكامل في tooltip، والقايمة بتتحرك أفقي
    sb.nav["quality"].setText("الجودة والأخطاء والدروس والحلول المقترحة لكل مشكلة")
    sb.sync_nav()
    app.processEvents()
    if sb.width() > CAP:
        fails.append("%dx%d: السقف اتعدّى — السايدبار %d" % (size[0], size[1], sb.width()))
    if sb.nav["quality"].toolTip() != "الجودة والأخطاء والدروس والحلول المقترحة لكل مشكلة":
        fails.append("%dx%d: الاسم الكامل مش في tooltip" % (size[0], size[1]))
    sb.nav["quality"].setText("الجودة")
    sb.sync_nav()
    app.processEvents()

    w.goto("chat")
    app.processEvents()
    ch = w.chat
    for nm, lab in (("input", "خانة الكتابة"), ("micBtn", "زرار المايك"), ("sendBtn", "زرار ابعت"), ("rateMsg", "سطر الحالة")):
        inside(ch, "الشات", getattr(ch, nm, None), lab)

    w.goto("plan")
    app.processEvents()
    pl = w.plan
    for b in pl.findChildren(QPushButton):
        if b.text().strip():
            inside(pl, "الخطة", b, b.text()[:20])
    w.close()


for size in ((1044, 740), (900, 620)):
    check(size)

# 3) النافذة نفسها ما تفتحش أطول من الشاشة المتاحة
w = zn.MainWindow()
w.show()
app.processEvents()
av = app.primaryScreen().availableGeometry()
if w.height() > av.height():
    fails.append("النافذة %d أطول من المساحة المتاحة %d — آخر الصفحة هيقع تحت شريط المهام" % (w.height(), av.height()))
w.close()

if fails:
    print("فشل:")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("ناجح: السايدبار كامل، والصفحات مش بتقطع تحت، والنافذة جوه الشاشة")
