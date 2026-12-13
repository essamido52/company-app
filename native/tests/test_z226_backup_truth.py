"""z226: النسخ والرجوع ما يقولوش «تم» وهما مش عارفين.

الخطر هنا ضياع بيانات: لو الرجوع فشل والصفحة قالت «تم»، المستخدم يفتكر إنه رجع
وهو لسه على النسخة الجديدة. الاختبار بيثبت:
1) رجوع فشل من غير نص سبب مايتقالش عليه «تم».
2) رجوع نجح مايعرضش «True» إنجليزي، بيعرض كلام عربي بيقول إنه رجع.
3) رجوع بيرجّع خطأ السيرفر زي ما هو.
4) مفيش رد خالص: كلام إن مفيش رد، ومفيش نجاح.
5) النسخة: المسار وعدد الملفات اللي رجعوا من السيرفر هما اللي بيتعرضوا.
6) النسخة فشلت: مفيش كلمة نجاح.
"""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication

OK_WORDS = ("تم", "✓", "اترجعت", "رجعت")
FAIL_WORDS = ("فشل", "مافيش", "مفيش", "مارجع", "مقدرت", "مش")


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
        # 1) فشل من غير نص سبب
        zn.api = lambda *a, **k: {"ok": False}
        zn.LAST_ERROR = {"text": ""}
        w.upd_rollback()
        t = w.sett.updMsg.text()
        assert not any(x in t for x in OK_WORDS), "الرجوع الفاشل بيتقال عليه نجاح: " + t

        # 2) نجاح
        zn.api = lambda *a, **k: {"ok": True}
        w.upd_rollback()
        t = w.sett.updMsg.text()
        assert "True" not in t, "الصفحة بتعرض True إنجليزي: " + t
        assert "رجعت" in t or "اترجعت" in t, "النجاح مش بيقول إنه رجع: " + t

        # 3) خطأ من السيرفر
        zn.api = lambda *a, **k: {"ok": False, "error": "مفيش نسخة قديمة محفوظة"}
        w.upd_rollback()
        t = w.sett.updMsg.text()
        assert "مفيش نسخة قديمة محفوظة" in t, "خطأ السيرفر مش ظاهر: " + t

        # 4) مفيش رد
        zn.api = lambda *a, **k: None
        w.upd_rollback()
        t = w.sett.updMsg.text()
        assert "مفيش رد" in t, "مفيش كلام عن غياب الرد: " + t
        assert "تم" not in t, "غياب الرد بيتقال عليه تم: " + t

        # 5) النسخة نجحت: المسار الحقيقي والعدد
        zn.api = lambda *a, **k: {"ok": True, "file": "/media/usb/zaynox-2026-12-13.zip", "files": 7}
        w.backup_drive("/media/usb")
        t = w.sett.driveNote.text()
        assert "/media/usb/zaynox-2026-12-13.zip" in t and "7" in t, "النسخة مش بتعرض المسار والعدد: " + t

        # 6) النسخة فشلت
        zn.api = lambda *a, **k: {"ok": False, "error": "المسار مش موجود"}
        zn.LAST_ERROR = {"text": "المسار مش موجود"}
        w.backup_drive("/media/usb")
        t = w.sett.driveNote.text()
        assert not any(x in t for x in ("اتحفظت", "✓")), "نسخة فاشلة بتقال عليها اتحفظت: " + t
    finally:
        zn.api = orig
    print("PASS z226")


if __name__ == "__main__":
    main()
