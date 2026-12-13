"""A56: كارت «اشرحلي الخطأ بالعربي» في صفحة الأخطاء والدروس.

بيبعت نص الخطأ لـ/api/clipboard/analyze ويعرض النوع والسطر المهم والملف والخطوة
الجاية، والنتيجة بتترسم سطر لكل لابل عشان ماتتراكبش.
"""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication

SENT = []
REPLY = {"ok": True, "kind": "python-module-missing", "summary": "موديول ناقص: البايثون مش لاقي حزمة",
         "key_line": "ModuleNotFoundError: No module named 'numpy'", "file": "src/train.py", "line": 12,
         "hints": ["ثبّت الحزمة: pip install numpy", "تأكد إنك شغال في البيئة الصح"], "confidence": "high"}


def fake_api(path, payload=None, *a, **k):
    SENT.append((path, dict(payload or {})))
    return REPLY if path.startswith("/api/clipboard/analyze") else {}


def msg_lines(page):
    return " | ".join(l.text() for l in page.errMsg.findChildren(zn.QLabel))


def main():
    app = QApplication(sys.argv[:1])
    zn.api = fake_api
    w = zn.MainWindow()
    w.resize(900, 620)
    w.show()
    app.processEvents()
    page = w.err

    # 1) الكارت موجود وفيه خانة لصق وزرار
    assert page.errIn is not None and page.errBtn.text() == "اشرحلي الخطأ"
    assert page.errMsg.isHidden(), "النتيجة ظاهرة قبل أي شرح"

    # 2) من غير نص: بيقول للعضو يلصق الأول، ومفيش نداء
    page.errIn.setPlainText("   ")
    page.errBtn.click()
    app.processEvents()
    assert "الصق رسالة الخطأ" in msg_lines(page), msg_lines(page)
    assert not [c for c in SENT if c[0].startswith("/api/clipboard/analyze")], SENT

    # 3) بنص: بيبعت النص نفسه للسيرفر ويعرض السطر والملف والخطوة الجاية
    page.errIn.setPlainText("Traceback ...\nModuleNotFoundError: No module named 'numpy'\n")
    page.errBtn.click()
    app.processEvents()
    calls = [c for c in SENT if c[0].startswith("/api/clipboard/analyze")]
    assert calls, SENT
    assert "numpy" in calls[-1][1].get("text", ""), calls[-1][1]
    out = msg_lines(page)
    for want in ("موديول ناقص", "ModuleNotFoundError", "src/train.py:12", "pip install numpy"):
        assert want in out, (want, out)
    assert not page.errMsg.isHidden()
    print("explain ->", out[:200])
    print("OK")


main()
