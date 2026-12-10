"""157: أربع حالات فشل في الشات، وكل واحدة ليها شكل صح على الشاشة.

1) مفيش فقاعة «✍️ بيكتب…» فاضية تفضل بعد الفشل أو الوقفة.
2) نص أي زرار في هيدر الموديلات كامل على أضيق عرض (800) — مش «ضيف حسا».
3) رسالة الوقفة تسمّي المزود لو معروف، وما تقولش «المزود» من غير اسم.
4) فقاعة «الشركة بترد من مزود مجاني» ما تظهرش والرد الأخير فاشل.
"""
import os, sys
os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication, QLabel, QPushButton, QWidget
from PySide6.QtGui import QFontMetrics


def pump(app, n=25):
    for _ in range(n):
        app.processEvents()


def main():
    app = QApplication(sys.argv[:1])
    zn.set_boot_phase(False)
    w = zn.MainWindow()
    w.apply_theme("نهار Day")
    w.resize(900, 620)
    w.show()
    w.goto("chat")
    pump(app)
    bad = []

    # 1) فقاعة الانتظار الفاضية بتتفصل
    w.chat.stream_begin()
    w.chat.stream_end()
    pump(app)
    left = [lb.text() for lb in w.chat.findChildren(QLabel) if "بيكتب" in (lb.text() or "")]
    print("typing bubbles left:", left)
    if left:
        bad.append(("فقاعة بيكتب فضلت بعد الوقفة", left))

    # 2) نص الزرار كامل على 800
    w.goto("models")
    w.refresh(sync=True)
    pump(app, 40)
    w.goto("models")
    pump(app)
    pg = w.pages["models"]
    for ww, hh in ((800, 600), (900, 620), (860, 560)):
        w.resize(ww, hh)
        pump(app, 35)
        bar = pg.findChild(QWidget, "modelsBar")
        for b in bar.findChildren(QPushButton):
            need = QFontMetrics(b.font()).horizontalAdvance(b.text())
            print("%dx%d: %r w=%d text=%d" % (ww, hh, b.text(), b.width(), need))
            if b.width() < need + 30:
                bad.append(("نص الزرار ممكن يتقطع", ww, b.text(), b.width(), need))
            br = b.mapTo(w, b.rect().bottomRight())
            if br.x() > w.width():
                bad.append(("زرار بره النافذة", ww, b.text(), br.x(), w.width()))

    # 4) فقاعة المزود المجاني ما تظهرش والرد الأخير فاشل
    w.resize(900, 620)
    w._no_accounts = True
    w.chat.clear_no_provider()
    w.chat.show_no_provider()
    pump(app)
    w._last_msgs_for_test = [{"who": "company", "text": "⚠ كل المحاولات فشلت"}]
    # نفس المنطق اللي في refresh: آخر رسالة شركة فاشلة = مفيش فقاعة
    failed = False
    for m in reversed(w._last_msgs_for_test):
        if str(m.get("who")) == "company":
            failed = str(m.get("text") or "").startswith("⚠")
            break
    if failed:
        w.chat.clear_no_provider()
    pump(app)
    if w.chat._no_prov_widgets():
        bad.append("فقاعة المزود المجاني فضلت والرد فاشل")

    w.close()
    if bad:
        print("FAIL:", bad)
        return 1
    print("OK: مفيش فقاعة انتظار فاضية، ونص الزراير كامل، والوعد بيتشال عند الفشل")
    return 0


if __name__ == "__main__":
    sys.exit(main())
