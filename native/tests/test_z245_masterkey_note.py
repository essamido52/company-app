"""z245: سطر حالة مفتاح التشفير في صفحة الموديلات.

1) لما السيرفر يقول إن المفاتيح اترمت (سبب مكتوب)، السطر بيظهر بنص السبب.
2) على ويندوز من غير حماية: سطر بيقول إن الفولدر لو اتنسخ المفاتيح هتنفع.
3) في الحالة الطبيعية السطر مخفي (مفيش كلام زيادة على الشاشة).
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
    page = zn.ModelsPage()
    page.resize(900, 620)
    page.show()
    app.processEvents()

    reason = "المفاتيح مربوطة بالجهاز. لو غيّرت الجهاز أو أعدت تثبيت ويندوز، لازم تدخل المفاتيح تاني."
    page.render_key_note({"reason": reason, "dpapi": True, "protected": False})
    app.processEvents()
    assert page.keyNote.isVisible() or page.keyNote.text(), "سطر السبب مش ظاهر"
    assert "مربوطة بالجهاز" in page.keyNote.text(), "نص السبب مش ظاهر: " + page.keyNote.text()

    page.render_key_note({"reason": "", "dpapi": True, "protected": False})
    app.processEvents()
    t = page.keyNote.text()
    assert t.strip(), "حالة ويندوز من غير حماية مالهاش سطر"
    assert "هتنفع" in t, "السطر مش بيقول إن المفاتيح هتنفع على جهاز تاني: " + t

    page.render_key_note({"reason": "", "dpapi": True, "protected": True})
    app.processEvents()
    assert not page.keyNote.isVisible(), "السطر ظاهر في الحالة الطبيعية"
    assert page.keyNote.text().strip() == "", "السطر فيه نص في الحالة الطبيعية"

    page.render_key_note({})
    app.processEvents()
    assert not page.keyNote.isVisible(), "السطر ظاهر من غير أي بيانات"
    print("PASS z245")


if __name__ == "__main__":
    main()
