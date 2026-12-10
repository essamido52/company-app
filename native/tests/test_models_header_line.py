"""161/162: وصف هيدر الموديلات سطر واحد، وكل زرار في صفحة الموديلات جوه النافذة.

الوصف: شرط واحد بس، مفيش أي شرط على الارتفاع — مع wordWrap شغال، معنى إن النص
على سطر واحد إن عرض النص كله داخل في عرض الليبل، والاتنين بيتقاسوا من نفس
الليبل (fontMetrics و width).

162: نفس اللي الأوديت بيقيسه على ويندوز لكل زرار ظاهر في الصفحة، مش الهيدر بس:
x >= 0 و x + width <= عرض النافذة، وكمان width >= minimumWidth. ده بيغطي زرار
كارت إضافة الحساب اللي كان بيطلع على x=-16.
"""
import os, sys
os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication, QLabel, QPushButton, QWidget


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
    for ww, hh in ((900, 620), (860, 560), (800, 600)):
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
        fm = d.fontMetrics()
        advance = fm.horizontalAdvance(d.text())
        print("%dx%d: desc w=%d h=%d advance=%d lineh=%d win=%d" %
              (ww, hh, d.width(), d.height(), advance, fm.height(), w.width()))
        # النص كله داخل في عرض الليبل = سطر واحد
        if advance > d.width() + 2:
            bad.append(("النص مش داخل في سطر واحد", ww, advance, d.width()))
        # الزراير تحت الوصف
        desc_bottom = d.mapTo(w, d.rect().bottomLeft()).y()
        btns = bar.findChildren(QPushButton)
        if not btns:
            bad.append(("مفيش زراير في الهيدر", ww))
        for b in btns:
            tl = b.mapTo(w, b.rect().topLeft())
            if tl.y() < desc_bottom:
                bad.append(("الزرار مش تحت الوصف", b.text(), ww, tl.y(), desc_bottom))
        # 162: كل زرار ظاهر في النافذة، مش الهيدر بس. ده نفس اللي الأوديت بيمشيه:
        # الزرار اللي كان بيطلع على x=-16 هو «ضيف حساب +» في شريط الموديلات،
        # والمسح من النافذة بيغطي أي مكان بيتبني فيه الصف.
        pump(app, 20)
        seen = 0
        for b in w.findChildren(QPushButton):
            if not b.isVisible() or b.width() <= 1:
                continue
            seen += 1
            tl = b.mapTo(w, b.rect().topLeft())
            br = b.mapTo(w, b.rect().bottomRight())
            if tl.x() < 0 or br.x() > w.width():
                bad.append(("زرار بره النافذة", b.text(), ww, tl.x(), br.x(), w.width()))
            if b.width() < b.minimumWidth():
                bad.append(("الحاوية أدت الزرار أقل من حدّه الأدنى", b.text(), ww,
                            b.width(), b.minimumWidth()))
            print("    %r x=%d x+w=%d w=%d min=%d" % (b.text(), tl.x(), br.x() + 1,
                                                      b.width(), b.minimumWidth()))
        print("  %dx%d: زراير ظاهرة اتقاست = %d" % (ww, hh, seen))
    w.close()
    if bad:
        print("FAIL:", bad)
        return 1
    print("OK: الوصف سطر واحد، والزراير تحته وجوه النافذة على 900 و860 و800")
    return 0


if __name__ == "__main__":
    sys.exit(main())
