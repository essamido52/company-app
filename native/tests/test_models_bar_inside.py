"""154: WrapRow بيلف على الحد الأدنى للعرض، مش على قياس جهاز معين.

العيب اللي اتشاف على ويندوز: زرار «ضيف حساب +» طلع على x=-16 لما عرض النافذة
900، لأن الشريط كان صف واحد أوسع من المتاح. الحل إن الشريط (واللي شبهه) يلف
لما مجموع الحد الأدنى للعرض يعدي المتاح. التست بيقيس الميكانيزم نفسه على
عرض ضيق محسوب، عشان الحكم ما يبقاش مبني على قياس لينكس.
"""
import os, sys
os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication, QPushButton, QWidget


def pump(app, n=20):
    for _ in range(n):
        app.processEvents()


def main():
    app = QApplication(sys.argv[:1])
    row = zn.WrapRow()
    row.setObjectName("testBar")
    btns = []
    for i in range(3):
        b = QPushButton("زرار %d" % (i + 1))
        b.setMinimumWidth(120)
        row.addWidget(b)
        btns.append(b)
    host = QWidget()
    from PySide6.QtWidgets import QVBoxLayout
    lay = QVBoxLayout(host)
    lay.setContentsMargins(0, 0, 0, 0)
    lay.addWidget(row)
    host.resize(260, 400)  # أقل من 3×120: لازم يلف
    host.show()
    pump(app)
    xs = [b.mapTo(host, b.rect().topLeft()).x() for b in btns]
    ys = [b.mapTo(host, b.rect().topLeft()).y() for b in btns]
    print("narrow: x=%s y=%s rowH=%d" % (xs, ys, row.height()))
    bad = []
    for b in btns:
        tl = b.mapTo(host, b.rect().topLeft())
        br = b.mapTo(host, b.rect().bottomRight())
        if tl.x() < 0 or br.x() > host.width():
            bad.append((b.text(), tl.x(), br.x(), host.width()))
    if len(set(ys)) < 2:
        bad.append("الشريط ما لافش على عرض ضيق")
    host.resize(420, 400)  # واسع: صف واحد
    pump(app)
    ys2 = [b.mapTo(host, b.rect().topLeft()).y() for b in btns]
    print("wide: y=%s" % (ys2,))
    if len(set(ys2)) != 1:
        bad.append("الشريط فضل ملفوف على عرض واسع")
    host.close()
    if bad:
        print("FAIL:", bad)
        return 1
    print("OK: بيلف على الضيق ويرجع صف واحد على الواسع، ومفيش زرار بره الحدود")
    return 0


if __name__ == "__main__":
    sys.exit(main())
