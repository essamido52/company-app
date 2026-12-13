"""z229: حفظ الإعدادات مايخليش الشاشة تقول حاجة والسيرفر على حاجة تانية.

1) الحفظ بيمرّر الإعدادات المحفوظة كلها (مش بيمسح مفاتيح تانية زي night_start).
2) لو الحفظ فشل، المفتاح بيرجع للحالة المحفوظة فعلًا، ومفيش «اتحفظ».
3) لو نجح، الرسالة «اتحفظ».
4) اللي بيتحفظ بيتقرأ من السيرفر بعد إعادة التشغيل (اختبار منفصل للباك-إند).
"""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication

SAVED = {"redact_pii": True, "semantic_cache": False, "free_only": False, "usage_count": True,
         "auto_build": True, "night_mode": True, "night_start": "22:00", "night_end": "07:00",
         "debate_mode": False, "daily_report": False, "auto_backup": False}


def main():
    app = QApplication(sys.argv[:1])
    w = zn.MainWindow()
    w.backend_state = "online"
    w.resize(900, 620)
    w.show()
    app.processEvents()
    w.refresh = lambda *a, **k: None
    orig = zn.api
    posted = {}
    try:
        def fake_api(path, body=None, timeout=10, **k):
            if path.startswith("/api/settings"):
                if body is not None:
                    posted.clear()
                    posted.update(body)
                    return dict(body)
                return dict(SAVED)
            return {}
        zn.api = fake_api
        w.sett.render({}, False, dict(SAVED))
        app.processEvents()

        # 1) الحفظ بيمرّر كل الإعدادات
        w.sett.piiChk.setChecked(False)
        app.processEvents()
        assert posted, "مفيش حفظ اتبعت"
        assert posted.get("night_start") == "22:00", "مفتاح تاني اتمسح من الإعدادات: " + str(posted)
        assert posted.get("redact_pii") is False, "القيمة الجديدة مش في الحفظ: " + str(posted)
        assert posted.get("free_only") is False, "قيمة السيرفر اتغيرت من غير طلب: " + str(posted)

        # 2) فشل الحفظ: المفتاح يرجع للحالة المحفوظة
        def fail_api(path, body=None, timeout=10, **k):
            if path.startswith("/api/settings"):
                if body is not None:
                    return None
                return dict(SAVED)
            return {}
        zn.api = fail_api
        w.sett.render({}, False, dict(SAVED))
        app.processEvents()
        w.sett.piiChk.setChecked(False)
        app.processEvents()
        msg = w.sett.settMsg.text()
        assert "خطأ" in msg or "فشل" in msg, "فشل الحفظ مش باين: " + msg
        assert "اتحفظ" != msg.strip(), "فشل الحفظ بيتقال عليه اتحفظ"
        assert w.sett.piiChk.isChecked() is True, "المفتاح فضل على قيمة مش محفوظة بعد الفشل"

        # 3) نجاح
        zn.api = fake_api
        w.sett.render({}, False, dict(SAVED))
        app.processEvents()
        w.sett.cacheChk.setChecked(True)
        app.processEvents()
        assert "اتحفظ" in w.sett.settMsg.text(), "النجاح مش باين: " + w.sett.settMsg.text()
    finally:
        zn.api = orig
    print("PASS z229")


if __name__ == "__main__":
    main()
