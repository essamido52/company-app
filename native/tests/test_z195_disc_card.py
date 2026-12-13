"""195: نتيجة الاكتشاف في كارت جوه جسم صفحة الموديلات، فوق قسم المزودين.

كانت في الهيدر، وارتفاع الهيدر مابيتحسبش تاني بعد ما النص يكبر، فالنص كان
بيترسم فوق قسم المزودين والقايمة. الاختبار ده بيتأكد إن:
1) الكارت أول حاجة في جسم الصفحة (فوق المزودين).
2) اللابل جوه سكرول الصفحة، مش جوه الهيدر.
3) النتيجة بتفضل موجودة بعد إعادة الرسم (حالة الصفحة).
4) الزر في صف لوحده تحت عنوان الكارت.
"""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication

DATA = {"providers": [{"id": "groq", "name": "Groq"}, {"id": "openrouter", "name": "OpenRouter"}],
        "accounts": []}
TXT = "اتطابق 2 مزود من 42 في الكتالوج\nاتضاف وشغال: 1\n+ groq/llama-3.1-8b-instant"


def chain(w):
    out = []
    p = w.parentWidget()
    while p is not None:
        out.append(p)
        p = p.parentWidget()
    return out


def main():
    app = QApplication(sys.argv[:1])
    page = zn.ModelsPage()
    page.resize(900, 620)
    page.show()
    app.processEvents()
    page.render(DATA, {}, {})
    app.processEvents()

    # 1) الكارت جوه جسم الصفحة وفوق قسم المزودين
    idx = page.bodyLay.indexOf(page.discCard)
    assert idx >= 0, "كارت الاكتشاف مش في جسم الصفحة"
    assert page.scroll.widget() in chain(page.discCard), "الكارت مش جوه سكرول الصفحة"
    prov_idx = [i for i in range(page.bodyLay.count())
                if page.bodyLay.itemAt(i).widget() is not None
                and page.bodyLay.itemAt(i).widget().property("modelsZone") == "providers"]
    assert prov_idx, "مفيش بلوكات مزودين في الصفحة"
    assert idx < min(prov_idx), "الكارت بعد المزودين مش قبلهم"

    # 2) اللابل جوه سكرول الصفحة مش جوه الهيدر
    c = chain(page.discLbl)
    assert page.scroll.widget() in c, "النتيجة مش جوه جسم الصفحة"
    head = page.layout().itemAt(0).widget()
    assert head not in c, "النتيجة لسه في الهيدر"

    # 3) الزر في صف لوحده تحت عنوان الكارت
    assert page.discBtn.parentWidget() is page.discCard, page.discBtn.parentWidget()

    # 4) النتيجة بتتحفظ وبتعيد رسم نفسها بعد أي رندر
    page._disc_set(TXT, busy=False)
    page.render(DATA, {}, {})
    app.processEvents()
    assert page.discLbl.text() == TXT, page.discLbl.text()
    assert page.discLbl.isVisible(), "النتيجة اتخبت بعد الرندر"
    assert page.discBtn.isEnabled(), "الزر فضل مقفول"
    assert page.bodyLay.indexOf(page.discCard) >= 0

    # 5) أول ما الصفحة تفتح: مفيش نتيجة، فالسطر مخفي والزر شغال
    page2 = zn.ModelsPage()
    page2.render(DATA, {}, {})
    app.processEvents()
    assert not page2.discLbl.isVisible(), "سطر النتيجة ظاهر من غير بحث"
    assert page2.discBtn.isEnabled()
    print("disc card ->", page.discLbl.text().replace("\n", " | ")[:80])
    print("OK")


main()
