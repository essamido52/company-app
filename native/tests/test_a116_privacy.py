"""A116: كارت «الخصوصية والكاش» في الإعدادات بيقول صراحةً اللغات المفحوصة
والاتصالات الخارجية الوحيدة وإن مفيش telemetry."""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication


def main():
    app = QApplication(sys.argv[:1])
    w = zn.MainWindow()
    w.resize(900, 620)
    w.show()
    app.processEvents()
    txt = " ".join(l.text() for l in w.sett.privLines)
    for want in ("Go", "Python", "Node.js", "GitHub", "Pollinations", "telemetry"):
        assert want in txt, (want, txt)
    assert "مفيش telemetry" in txt, txt
    assert all(l.wordWrap() for l in w.sett.privLines), "فيه سطر مش بيلف"
    assert all(not l.isHidden() for l in w.sett.privLines), "فيه سطر مخفي"
    # الكارت لسه فيه المفاتيح القديمة (مفيش حاجة اتشالت)
    for chk in (w.sett.piiChk, w.sett.freeChk, w.sett.cacheChk):
        assert chk is not None
    print("privacy ->", txt.replace("\n", " | ")[:180])
    print("OK")


main()
