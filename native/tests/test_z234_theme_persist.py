"""z234: الثيم المختار بيتحفظ ويرجع بعد إعادة التشغيل.

1) اختيار ثيم من المستخدم بيتبعت للسيرفر مع باقي إعدادات العرض.
2) عند الفتح، الثيم المحفوظ بيتطبق (مش «نهار Day» على طول).
3) اسم ثيم مش معروف في الملف المحفوظ مايكسرش البرنامج، بيرجع للأول.
"""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication


def main():
    app = QApplication(sys.argv[:1])
    names = list(zn.THEMES.keys())
    assert len(names) >= 2, "محتاج على الأقل ثيمين للاختبار"
    other = names[1]
    w = zn.MainWindow()
    w.backend_state = "online"
    w.resize(900, 620)
    w.show()
    app.processEvents()
    w.refresh = lambda *a, **k: None
    orig = zn.api
    posted = []
    try:
        # 1) الاختيار بيتحفظ
        zn.api = lambda path, body=None, **k: (posted.append((path, body)) or {"ok": True})
        w.sidebar.themeBox.setCurrentText(other)
        app.processEvents()
        sent = [b for p, b in posted if p == "/api/uiprefs" and isinstance(b, dict) and b.get("theme")]
        assert sent, "اختيار الثيم ماتبعتش للسيرفر: " + str(posted[:3])
        assert sent[-1]["theme"] == other, "الثيم اللي اتبعت مش اللي المستخدم اختاره"

        # 2) الثيم المحفوظ بيتطبق عند الفتح
        posted.clear()
        zn.api = lambda path, body=None, **k: ({"theme": other, "window": {"w": 900, "h": 620, "x": 10, "y": 10}}
                                              if path.startswith("/api/uiprefs") else {})
        w2 = zn.MainWindow()
        w2.backend_state = "online"
        w2.resize(900, 620)
        w2.show()
        app.processEvents()
        w2._restore_geom()
        app.processEvents()
        assert w2.sidebar.themeBox.currentText() == other, "الثيم المحفوظ ماتطبقش: " + w2.sidebar.themeBox.currentText()

        # 3) اسم مش معروف مايكسرش
        zn.api = lambda path, body=None, **k: ({"theme": "ثيم مش موجود", "window": {"w": 900, "h": 620}} if path.startswith("/api/uiprefs") else {})
        w3 = zn.MainWindow()
        w3.backend_state = "online"
        w3.resize(900, 620)
        w3.show()
        app.processEvents()
        w3._restore_geom()
        app.processEvents()
        assert w3.sidebar.themeBox.currentText() in names, "الثيم بقى قيمة غريبة: " + w3.sidebar.themeBox.currentText()
    finally:
        zn.api = orig
    print("PASS z234")


if __name__ == "__main__":
    main()
