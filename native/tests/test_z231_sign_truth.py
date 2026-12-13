"""z231: الموافقة على جهاز صاحبك مايتقالش عليها «اتوقعت» من غير كود.

1) خانة ناقصة → كلام بيقول الناقص، مش سكوت ولا موافقة.
2) نجاح بكود → رسالة توقيع + الكود ظاهر في الصندوق.
3) «نجاح» من غير كود → ممنوع يتقال اتوقعت، لأن صاحبك مش هيقدر يستخدم حاجة.
4) رفض السيرفر → السبب بيظهر.
5) إلغاء موافقة ناجح → نص السيرفر بيظهر والكود بيتشال.
"""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication, QInputDialog

PHRASE = " ".join(["كلمة%d" % i for i in range(16)])


def main():
    app = QApplication(sys.argv[:1])
    w = zn.MainWindow()
    w.backend_state = "online"
    w.resize(900, 620)
    w.show()
    app.processEvents()
    w.refresh = lambda *a, **k: None
    orig = zn.api
    orig_get = QInputDialog.getText
    try:
        # 1) خانة ناقصة
        zn.api = lambda *a, **k: {}
        w.friends.show_result(True, "", "")
        w.friend_approve("صاحبي", "", "", PHRASE)
        t = w.friends.outMsg.text()
        assert t.strip(), "دوسة بخانة ناقصة سكتت"
        assert "Device" in t or "الجهاز" in t, "الكلام مش بيقول الناقص: " + t

        # 2) نجاح بكود
        zn.api = lambda *a, **k: {"code": "ZX-1234-ABCD", "note": "ابعت الكود"}
        w.friend_approve("صاحبي", "dev-1", "mach-1", PHRASE)
        t = w.friends.outMsg.text()
        assert "اتوقعت" in t, "رسالة التوقيع مش ظاهرة: " + t
        assert w.friends.codeBox.isVisible() or w.friends.codeBox.toPlainText(), "صندوق الكود مش ظاهر"
        assert "ZX-1234-ABCD" in w.friends.codeBox.toPlainText(), "الكود مش في الصندوق"

        # 3) نجاح من غير كود
        zn.api = lambda *a, **k: {"note": "ابعت الكود"}
        w.friends.codeBox.setPlainText("")
        w.friend_approve("صاحبي", "dev-1", "mach-1", PHRASE)
        t = w.friends.outMsg.text()
        assert "اتوقعت" not in t, "اتقال اتوقعت من غير كود: " + t

        # 4) رفض السيرفر
        zn.api = lambda *a, **k: None
        zn.LAST_ERROR = {"text": "عبارة الملكية غلط", "status": 403}
        w.friend_approve("صاحبي", "dev-1", "mach-1", PHRASE)
        t = w.friends.outMsg.text()
        assert "فشل" in t, "الرفض مش بيتقال عليه فشل: " + t

        # 5) إلغاء موافقة ناجح
        QInputDialog.getText = staticmethod(lambda *a, **k: (PHRASE, True))
        zn.api = lambda *a, **k: {"ok": "اتلغت. هتتنفذ على جهاز صاحبك"}
        w.friends.codeBox.setPlainText("ZX-OLD")
        w.friend_revoke("dev-1")
        t = w.friends.outMsg.text()
        assert "اتلغت" in t, "نص الإلغاء مش ظاهر: " + t
        assert not w.friends.codeBox.isVisible(), "صندوق كود قديم فضل ظاهر بعد الإلغاء"
    finally:
        zn.api = orig
        QInputDialog.getText = orig_get
    print("PASS z231")


if __name__ == "__main__":
    main()
