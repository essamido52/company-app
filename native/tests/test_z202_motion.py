"""202 (بند 55): حركة خفيفة في الانتقالات ومؤشر شغل، وبتقف مع «تقليل الحركة».

الدليل هنا بيت: الحركة نفسها بتتقاس بوجود أنيميشن شغال ومدته، واللي بيقفلها هو
reduce_motion() — متغير ZAYNOX_REDUCE_MOTION أو إعداد النظام اللي Qt بيوصّله.
"""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication

PROJECTS = [{"name": "demo", "status": "running", "accepted": 1, "total": 3}]


def main():
    app = QApplication(sys.argv[:1])
    os.environ.pop("ZAYNOX_REDUCE_MOTION", None)
    assert zn.reduce_motion() is False, "الحركة متقفلة من غير ما حد يطلب"
    assert zn.motion_ms(180) == 180

    w = zn.MainWindow()
    w.resize(900, 620)
    w.show()
    app.processEvents()

    # 1) انتقال الصفحة فيه أنيميشن شغال ومدته معروفة
    w.goto("home")
    app.processEvents()
    a = getattr(w, "_motion_anim", None)
    assert a is not None, "مفيش انتقال متحرك بين الصفحات"
    assert a.duration() == zn.MOTION_MS and a.state().name in ("Running", "Running "), a.duration()
    assert a.currentTime() >= 0
    print("transition ms ->", a.duration(), "state ->", a.state().name)

    # 2) مؤشر الشغل بينبض طول ما فيه مشروع شغال، وماينبضش لو كله واقف
    w.home.render(PROJECTS, True, "z202")
    app.processEvents()
    p = getattr(w.home, "_pulse_anim", None)
    assert p is not None and p.duration() == zn.MOTION_PULSE_MS, "مفيش مؤشر شغل بينبض"
    w.home.render([{"name": "demo", "status": "done", "accepted": 3, "total": 3}], True, "z202")
    app.processEvents()
    assert getattr(w.home, "_pulse_anim", None) is None, "النبضة شغالة ومفيش شغل"
    print("pulse ms ->", p.duration(), "loops ->", p.loopCount())

    # 3) «تقليل الحركة»: مفيش أنيميشن خالص، والواجهة لسه بتتنقل
    os.environ["ZAYNOX_REDUCE_MOTION"] = "1"
    try:
        assert zn.reduce_motion() is True
        assert zn.motion_ms(180) == 0
        w.goto("chat")
        app.processEvents()
        assert getattr(w, "_motion_anim", None) is None, "فيه حركة و«تقليل الحركة» مطلوب"
        w.home.render(PROJECTS, True, "z202")
        app.processEvents()
        assert getattr(w.home, "_pulse_anim", None) is None, "النبضة شغالة و«تقليل الحركة» مطلوب"
        assert w.stack.currentWidget() is not None, "التنقل اتكسر لما الحركة اتقفلت"
    finally:
        os.environ.pop("ZAYNOX_REDUCE_MOTION", None)
    print("OK")


main()
