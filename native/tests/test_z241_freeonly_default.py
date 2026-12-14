"""z241: «مجاني بس» مفتوح من الأول، وجنبه سطر بيقول إن قفله معناه فلوس.

1) السطر اللي جنب المفتاح فيه كلمة الفلوس صريحة، ومكتوب إن ده الافتراضي.
2) من غير إعدادات من السيرفر، المفتاح يبدأ مفتوح (مش مقفول).
3) لو السيرفر قال مقفول، الشاشة تعرضه مقفول (حالة المستخدم بتتحترم).
"""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication, QLabel


def note_text(page):
    # سطر الشرح هو الـQLabel اللي بعد المفتاح في نفس الكارت
    lay = page.freeChk.parentWidget().layout()
    out = []
    for i in range(lay.count()):
        w = lay.itemAt(i).widget()
        if isinstance(w, QLabel):
            out.append(w.text())
    return "\n".join(out)


def main():
    app = QApplication(sys.argv[:1])
    page = zn.SettingsPage()
    page.resize(900, 620)
    page.show()
    app.processEvents()

    t = note_text(page)
    assert "فلوس" in t, "السطر جنب «مجاني بس» مش بيقول إن قفله فلوس: " + t
    assert "الافتراضي" in t, "السطر مش بيقول إن ده الافتراضي: " + t

    # من غير إعدادات: مفتوح
    page.render({}, False, None)
    app.processEvents()
    assert page.freeChk.isChecked() is True, "«مجاني بس» بيبدأ مقفول"

    # السيرفر قال مقفول: يبقى مقفول
    page.render({}, False, {"free_only": False})
    app.processEvents()
    assert page.freeChk.isChecked() is False, "اختيار المستخدم (مقفول) مش محترم"
    print("PASS z241")


if __name__ == "__main__":
    main()
