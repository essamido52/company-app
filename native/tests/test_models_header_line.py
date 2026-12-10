"""155: وصف هيدر الموديلات ياخد عرض سطره الواحد كحد أدنى، والصف يلف بدل ما يتعصر.

z154 لف الشريط في WrapRow، لكن الوصف كان لسه بيتعصر في عمود بعرض 60 بكسل
(4 سطور) جنب الزراير. الصح: الوصف سطر واحد، ولما المساحة ما تكفيش الزراير تنزل
تحته.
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
    pump(app)
    w.refresh(sync=True)
    pump(app, 40)
    w.goto("models")
    pump(app, 40)
    pg = w.pages["models"]
    bad = []
    for ww, hh in ((900, 620), (860, 560)):
        w.resize(ww, hh)
        pump(app, 40)
        bar = pg.findChild(QWidget, "modelsBar")
        if bar is None:
            print("FAIL: مفيش شريط موديلات")
            return 1
        desc = [lb for lb in bar.findChildren(QLabel) if "الحالة" in lb.text()]
        if not desc:
            print("FAIL: مفيش وصف الهيدر")
            return 1
        d = desc[0]
        one = QFontMetrics(d.font()).horizontalAdvance(d.text())
        # 158: ارتفاع السطر الواحد بيتقاس بمرجع بنفس الستايل ونفس النص في نفس
        # الصفحة (نفس القواعد بتاعة الخط)، مش بفونت تاني ولا بعدد حروف. على خطوط
        # الرانر الويدجت بيرسم السطر 19 بينما القياس من برّه كان بيرجّع 14، فالشرط
        # القديم كان بيفشّل سطر واحد سليم.
        ref = QLabel(d.text())
        ref.setObjectName(d.objectName())
        ref.setParent(pg)
        ref.setWordWrap(False)
        ref.ensurePolished()   # الستايل بيتطبق، والخط بيبقى هو اللي هيتعرض
        line_h = ref.sizeHint().height()
        ref.hide()
        ref.setParent(None)
        ref.deleteLater()
        pump(app, 3)
        print("%dx%d: desc w=%d h=%d oneline=%d lineh=%d bar=%d win=%d" %
              (ww, hh, d.width(), d.height(), one, line_h, bar.width(), w.width()))
        if d.width() < one:
            bad.append(("الوصف اتعصر", ww, d.width(), one))
        if d.height() > line_h * 2:
            bad.append(("الوصف بقى أكتر من سطرين", ww, d.height(), line_h))
        if d.height() > line_h + 3:
            bad.append(("الوصف مش سطر واحد", ww, d.height(), line_h))
        if d.height() >= line_h * 2 - 3:
            bad.append(("الوصف بقى سطرين", ww, d.height(), line_h))
        # 156: سطر الزراير تحت الوصف دايمًا، وكل زرار جوه حدود النافذة
        desc_bottom = d.mapTo(w, d.rect().bottomLeft()).y()
        btns = bar.findChildren(QPushButton)
        if not btns:
            bad.append(("مفيش زراير في الهيدر", ww))
        for b in btns:
            tl = b.mapTo(w, b.rect().topLeft())
            br = b.mapTo(w, b.rect().bottomRight())
            if tl.y() < desc_bottom:
                bad.append(("الزرار مش تحت الوصف", b.text(), ww, tl.y(), desc_bottom))
            if tl.x() < 0 or br.x() > w.width():
                bad.append(("زرار بره النافذة", b.text(), ww, tl.x(), br.x(), w.width()))
    w.close()
    if bad:
        print("FAIL:", bad)
        return 1
    print("OK: الوصف سطر واحد وعرضه بحد أدنى سطره، ومفيش زرار بره الصفحة")
    return 0


if __name__ == "__main__":
    sys.exit(main())
