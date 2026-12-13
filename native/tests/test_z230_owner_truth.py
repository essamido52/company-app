"""z230: تسجيل الملكية مايسكتش، ومابيقولش نجاح من غير عبارة استرجاع.

1) دوسة بخانة فاضية → كلام بيقول الناقص، مش سكوت.
2) السيرفر رفض بسبب → السبب بيظهر.
3) مفيش رد من السيرفر → كلام بيقول إن مفيش رد.
4) نجاح بعبارة → العبارة وتنبيه حفظها بيظهروا.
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
    w = zn.MainWindow()
    w.backend_state = "online"
    w.resize(900, 620)
    w.show()
    app.processEvents()
    w.refresh = lambda *a, **k: None
    orig = zn.api
    try:
        # 1) خانة فاضية
        zn.api = lambda *a, **k: {}
        w.owner.phraseLbl.setText("")
        w.owner_register("", "pass12345678")
        t = w.owner.phraseLbl.text()
        assert t.strip(), "دوسة باسم فاضي سكتت من غير أي كلام"
        assert "اسم" in t, "الكلام مش بيقول إن اسم المستخدم ناقص: " + t
        w.owner.phraseLbl.setText("")
        w.owner_register("mo", "")
        t = w.owner.phraseLbl.text()
        assert t.strip() and "باسورد" in t, "دوسة بباسورد فاضي سكتت: " + t

        # 2) رفض بسبب
        zn.api = lambda *a, **k: {"error": "الباسورد قصير، لازم ١٢ حرف"}
        w.owner_register("mo", "short")
        t = w.owner.phraseLbl.text()
        assert "الباسورد قصير" in t, "سبب الرفض مش ظاهر: " + t

        # 3) مفيش رد
        zn.api = lambda *a, **k: None
        zn.LAST_ERROR = {"text": "", "status": 0}
        w.owner_register("mo", "pass12345678")
        t = w.owner.phraseLbl.text()
        assert "فشل" in t, "غياب الرد مش بيتقال عليه فشل: " + t

        # 4) نجاح بعبارة
        zn.api = lambda *a, **k: {"phrase": ["بيت", "قمر", "بحر", "شمس"], "warning": "احفظ العبارة"}
        w.owner_register("mo", "pass12345678")
        t = w.owner.phraseLbl.text()
        assert "بيت" in t and "قمر" in t, "العبارة مش ظاهرة: " + t
        assert "احفظ" in t, "تنبيه الحفظ مش ظاهر: " + t
    finally:
        zn.api = orig
    print("PASS z230")


if __name__ == "__main__":
    main()
