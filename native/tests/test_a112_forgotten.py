"""A112: كارت «اللي ممكن يكون منسي» في صفحة المواصفات.

بينادي /api/project/forgotten للمشروع المختار ويعرض العناصر الناقصة من ملفات
المشروع نفسها (من غير طلب موديل ولا كتابة).
"""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication

SENT = []
REPLY = {"ok": True, "items": [
    {"id": "readme", "title": "مفيش README", "why": "المشروع مالوش ملف تعريف"},
    {"id": "gitignore", "title": "مفيش .gitignore", "why": "ملفات البناء ممكن تتدخل في النسخة"},
], "note": "من ملفات المشروع نفسها بس"}


def fake_api(path, payload=None, *a, **k):
    SENT.append(str(path))
    if str(path).startswith("/api/project/forgotten"):
        return REPLY
    return {}


def lines(page):
    return " | ".join(l.text() for l in page.forgotMsg.findChildren(zn.QLabel))


def main():
    app = QApplication(sys.argv[:1])
    zn.api = fake_api
    w = zn.MainWindow()
    w.resize(900, 620)
    w.show()
    app.processEvents()
    page = w.spec
    assert page.forgotBtn.text() == "افحص المشروع"
    assert page.forgotMsg.isHidden(), "النتيجة ظاهرة قبل أي فحص"

    class FakeBox:
        def __init__(self, val):
            self.val = val

        def currentData(self):
            return self.val

        def currentText(self):
            return self.val or ""

    # من غير مشروع: بيقول اختار مشروع، ومفيش نداء
    real_box = page.projBox
    page.projBox = FakeBox("")
    page.forgotBtn.click()
    app.processEvents()
    assert "اختار مشروع" in lines(page), lines(page)
    assert not [c for c in SENT if "forgotten" in c], SENT

    # بمشروع: بينادي بالاسم الصح ويعرض العناصر
    page.projBox = FakeBox("llm-core")
    page.forgotBtn.click()
    app.processEvents()
    calls = [c for c in SENT if "forgotten" in c]
    assert calls and "project=llm-core" in calls[-1], calls
    out = lines(page)
    assert "2 حاجة" in out and "مفيش README" in out and "مفيش .gitignore" in out, out
    assert not page.forgotMsg.isHidden()
    page.projBox = real_box
    print("forgotten ->", out[:160])
    print("OK")


main()
