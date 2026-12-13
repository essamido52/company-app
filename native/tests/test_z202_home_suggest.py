"""202 (بند 189): «ناقصك إيه» في الرئيسية — نفس اقتراحات صفحة الموديلات.

الاختبار بيتأكد إن الكارت بيظهر بالاقتراحات لما تيجي، وبيتخبى لما القايمة فاضية،
وإن الزر بيروح على صفحة الموديلات، وإن الحالة بتتعرض بالعربي.
"""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication

ITEMS = [
    {"name": "Groq", "kind": "مزود", "how": "ضيف مفتاح API من صفحة الموديلات", "status": "missing"},
    {"name": "OpenCode", "kind": "أداة", "how": "ثبّتها على الجهاز الأول", "status": "ok"},
]


def labels(w):
    return [l.text() for l in w.findChildren(zn.QLabel)]


def main():
    app = QApplication(sys.argv[:1])
    w = zn.MainWindow()
    w.resize(900, 620)
    w.show()
    app.processEvents()

    home = w.home
    # 1) من غير اقتراحات: الكارت مخفي
    home.render_suggest([])
    app.processEvents()
    assert not home.sugCard.isVisible(), "كارت «ناقصك إيه» ظاهر من غير اقتراحات"

    # 2) بالاقتراحات: الكارت ظاهر وفيه الاسم والشرح والحالة بالعربي
    home.render_suggest(ITEMS)
    app.processEvents()
    assert home.sugCard.isVisible(), "الكارت مش ظاهر مع إن فيه اقتراحات"
    txt = " | ".join(labels(home.sugCard))
    for want in ("Groq", "OpenCode", "ضيف مفتاح API من صفحة الموديلات", "متظبط", "مش متظبط"):
        assert want in txt, (want, txt)
    assert "missing" not in txt and "ok  ·" not in txt, txt
    print("home suggestions ->", txt[:160])

    # 3) الزر بيروح على صفحة الموديلات
    home.sugGo.click()
    app.processEvents()
    cur = w.stack.currentWidget()
    inside = cur is w.models or w.models in list(getattr(cur, "sections", {}).values())
    assert inside, "الزر ماراحش لصفحة الموديلات: " + type(cur).__name__
    print("after click ->", type(cur).__name__)

    # 4) الاقتراحات مبتتضاعفش مع كل رندر
    home.render_suggest(ITEMS)
    home.render_suggest(ITEMS)
    app.processEvents()
    assert " | ".join(labels(home.sugCard)).count("Groq") == 1, "الصفوف اتكررت"
    print("OK")


main()
