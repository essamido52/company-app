"""z225: بوابة الجودة لازم تقول الحقيقة، مش «عدّى» وهي مش عارفة.

التلات حالات اللي البوابة كانت بتكدب فيها:
1) فحص فاشل لازم يظهر «فشل»، واللي عدّى يظهر «عدّى ✓» — واحد بواحد.
2) الفحص اللي بيتخطى («مش مطبّق») بيتحسب فشل، مش نجاح، والملخص بيقوله.
3) لو السيرفر مردّش، الصفحة ماتقولش «الفحص خلص من غير نتايج» — ده كلام مش حقيقي.
وكمان: نتيجة مشروع ما تفضلش معروضة على مشروع تاني.
"""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication, QLabel

GATES = [
    {"name": "نقطة 1", "applicable": True, "passed": True, "findings": []},
    {"name": "نقطة 2", "applicable": True, "passed": False, "findings": ["الكود مش موجود"]},
    {"name": "نقطة 3", "applicable": False, "passed": False, "findings": []},
]


def body_text(page):
    # العناصر القديمة بتتفضل في الشجرة لحد deleteLater، فالمعروض للمستخدم
    # هو اللي ظاهر بس.
    return "\n".join(l.text() for l in page.listBox.findChildren(QLabel) if l.isVisibleTo(page.listBox))


def main():
    app = QApplication(sys.argv[:1])
    page = zn.GatesPage()
    page.resize(900, 620)
    page.show()
    app.processEvents()
    page.render(GATES, ran=True)
    app.processEvents()

    body = body_text(page)
    assert body.count("عدّى ✓") == 1, "عدد «عدّى ✓» مش مطابق: " + body
    assert body.count("فشل") == 1, "الفحص الفاشل مش ظاهر كفشل مرة واحدة: " + body
    assert "مش مطبّق" in body, "الفحص المتخطى مش ظاهر: " + body

    # 2) الملخص لازم يعدّ المتخطى فشل
    sum_lbl = getattr(page, "sumLbl", None)
    assert sum_lbl is not None, "مفيش سطر ملخص للفحص"
    s = sum_lbl.text()
    assert "عدّى 1" in s, "الملخص مش بيعدّ اللي عدّى: " + s
    assert "فشل 2" in s, "الملخص مش بيعدّ الفاشل والمتخطى فشل: " + s
    assert "1 مش مطبّق" in s, "الملخص مش بيقول إن فيه متخطى: " + s

    # 3) السيرفر مردّش: ممنوع «الفحص خلص من غير نتايج»
    zn_api = zn.api
    try:
        zn.api = lambda *a, **k: None
        w = zn.MainWindow()
        w.backend_state = "online"
        w.resize(900, 620)
        w.show()
        app.processEvents()
        w.current_project = "proj-a"
        w.run_gates()
        app.processEvents()
        t = body_text(w.gates)
        assert "الفحص خلص من غير نتايج" not in t, "البوابة بتقول خلص من غير نتايج والسيرفر مردّش: " + t
        assert "ماقدرش" in t or "فشل" in t, "مفيش كلام بيقول إن الفحص ماحصلش: " + t
        assert w.gates_result is None, "نتيجة فاشلة اتخزنت كأنها نتيجة"

        # 4) نتيجة مشروع ما تفضلش على مشروع تاني
        zn.api = lambda *a, **k: {"gates": GATES}
        w.run_gates()
        app.processEvents()
        assert "نقطة 1" in body_text(w.gates), "الفحص الناجح مش ظاهر"
        w.refresh = lambda *a, **k: w.gates.render(w.gates_result or [], ran=w.gates_result is not None)
        w.pick_project("proj-b")
        app.processEvents()
        t2 = body_text(w.gates)
        assert "نقطة 1" not in t2, "نتيجة مشروع قديم فضلت معروضة على مشروع تاني: " + t2
    finally:
        zn.api = zn_api
    print("PASS z225")


if __name__ == "__main__":
    main()
