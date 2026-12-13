"""z227: تقرير التشخيص لازم يتكتب فعلًا، ومفيهوش أي سر.

1) الملف بيتكتب في المسار اللي الصفحة بتقوله، ومحتواه هو اللي رجع من السيرفر.
2) تقرير فاضي مايتقالش عليه «اتحفظ» — تقرير فاضي مش تقرير.
3) لو التنزيل فشل، الملف القديم مايتلمسش.
4) مفيش أي توكن أو مفتاح من بيئة التشغيل بيتكتب في الملف.
"""
import os
import re
import sys
import tempfile

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication

SECRETS = ("sk-live-TESTSECRET123", "tok-TESTSECRET456")


def main():
    app = QApplication(sys.argv[:1])
    home = tempfile.mkdtemp(prefix="zxdiag")
    old = {k: os.environ.get(k) for k in ("HOME", "USERPROFILE", "OPENAI_API_KEY", "COMPANYAPP_TOKEN")}
    os.environ["HOME"] = home
    os.environ["USERPROFILE"] = home
    os.environ["OPENAI_API_KEY"] = SECRETS[0]
    os.environ["COMPANYAPP_TOKEN"] = SECRETS[1]
    path = os.path.join(home, "zaynox-diag.txt")
    w = zn.MainWindow()
    w.backend_state = "online"
    w.resize(900, 620)
    w.show()
    app.processEvents()
    w.refresh = lambda *a, **k: None
    orig = zn.api_text
    try:
        body = "تقرير التشخيص\nالمحرك: شغال\nالمشاريع: 3\n"
        zn.api_text = lambda *a, **k: (body, None)
        w.diag_download()
        assert os.path.isfile(path), "الملف مش موجود في المسار اللي الصفحة قالته: " + path
        got = open(path, encoding="utf-8").read()
        assert got == body, "محتوى الملف مش هو اللي رجع من السيرفر"
        msg = w.sett.updMsg.text()
        assert path in msg, "رسالة النجاح مش فيها المسار: " + msg
        for s in SECRETS:
            assert s not in got, "الملف فيه سر من البيئة: " + s
        # مسح المحتوى كله بأنماط المفاتيح، مش بس التأكد من كلمة معينة
        for pat in (r"sk-[A-Za-z0-9_\-]{8,}", r"ghp_[A-Za-z0-9]{8,}", r"gho_[A-Za-z0-9]{8,}",
                    r"(?i)(api[_-]?key|token|password|secret)\s*[=:]\s*\S+"):
            assert not re.search(pat, got), "الملف فيه حاجة شكلها مفتاح: " + pat

        # 2) تقرير فاضي
        zn.api_text = lambda *a, **k: ("", None)
        os.remove(path)
        w.diag_download()
        msg = w.sett.updMsg.text()
        assert not os.path.exists(path), "اتكتب ملف فاضي واتقال عليه اتحفظ"
        assert "اتحفظ" not in msg, "تقرير فاضي بيتقال عليه اتحفظ: " + msg

        # 3) فشل التنزيل مايلمسش الملف القديم
        with open(path, "w", encoding="utf-8") as f:
            f.write("قديم")
        zn.api_text = lambda *a, **k: (None, "الاتصال مقطوع")
        w.diag_download()
        assert open(path, encoding="utf-8").read() == "قديم", "الملف القديم اتلمس في الفشل"
        msg = w.sett.updMsg.text()
        assert "فشل" in msg and "الاتصال مقطوع" in msg, "رسالة الفشل مش واضحة: " + msg
    finally:
        zn.api_text = orig
        for k, v in old.items():
            if v is None:
                os.environ.pop(k, None)
            else:
                os.environ[k] = v
    print("PASS z227")


if __name__ == "__main__":
    main()
