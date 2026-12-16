"""z264: حالة الاختصار العام لازم توصل للشاشة، ولو فشل التسجيل السبب يبان.

التسجيل الحقيقي محتاج ويندوز، فالفشل هنا محقون (كلاس مزيف بنفس الواجهة)، والنجاح
برضه محقون، وفيه كمان الحالة الحقيقية على الجهاز ده (لينكس: الاختصار العام ويندوز بس)
عشان نتأكد إن اللي بيتعرض هو الحقيقة مش نص ثابت.
"""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication

fails = []


def check(cond, msg):
    if not cond:
        fails.append(msg)


class FakeHotkey:
    """نفس الواجهة اللي hotkey_state_text بيقراها."""

    def __init__(self, available, note):
        self.available = available
        self.note = note


def main():
    app = QApplication(sys.argv[:1])
    zn.set_boot_phase(False)
    w = zn.MainWindow()

    # 1) فشل التسجيل: السبب بيوصل زي ما هو، ومفيش أي كلام إنه شغال
    why = ("Ctrl+Alt+J محجوز لبرنامج تاني على الجهاز، فالسؤال السريع من بره "
           "البرنامج مش متاح دلوقتي. جوه البرنامج Ctrl+J شغال.")
    txt = zn.hotkey_state_text(FakeHotkey(False, why))
    check(why in txt, "سبب الفشل مش في السطر: %r" % txt)
    check("Ctrl+Alt+J شغال" not in txt, "السطر بيدّعي إن الاختصار العام شغال: %r" % txt)
    w.sett.render_hotkey(txt)
    check(w.sett.hotkeyLbl.text() == txt, "السطر مش واصل للشاشة: %r" % w.sett.hotkeyLbl.text())
    check(w.sett.hotkeyLbl.isVisible() or w.sett.hotkeyLbl.text(), "اللابل مش متستخدم")

    # 2) نجاح: نفس المسار
    ok = zn.hotkey_state_text(FakeHotkey(True, "شغال من أي برنامج: Ctrl+Alt+J"))
    w.sett.render_hotkey(ok)
    check("شغال من أي برنامج" in w.sett.hotkeyLbl.text(), "حالة النجاح مش ظاهرة: %r" % w.sett.hotkeyLbl.text())

    # 3) من غير أي سبب: مابيدّعيش نجاح
    empty = zn.hotkey_state_text(FakeHotkey(False, ""))
    check("لسه ما اتسجّلش" in empty, "الحالة الفاضية مالهاش نص: %r" % empty)

    # 4) الحالة الحقيقية على الجهاز ده (مش ويندوز): ويندوز بس، وCtrl+J جوه البرنامج
    hk = zn.GlobalHotkey()
    hk.start()
    check(hk.available is False, "على غير ويندوز الاختصار العام ادّعى إنه متاح")
    real = zn.hotkey_state_text(hk)
    check("ويندوز" in real, "سبب عدم التوفر مش مذكور: %r" % real)
    check("Ctrl+Alt+J شغال" not in real, "السطر الحقيقي بيدّعي إن الاختصار العام شغال: %r" % real)

    # 5) والنافذة بتعرض الحالة الحقيقية بتاعتها من نفس الدالة
    w.sett.render_hotkey(zn.hotkey_state_text(w.hotkey))
    check("ويندوز" in w.sett.hotkeyLbl.text(), "الإعدادات مش بتعرض الحالة الحقيقية: %r" % w.sett.hotkeyLbl.text())

    # 6) الإيقاف موجود ومابيرميش (وبيسيب الحالة مقفولة)
    hk.stop()
    check(hk.available is False, "بعد الإيقاف الحالة فضلت متاحة")

    # 7) الاختصار الداخلي زي ما هو
    check(w.quickSc.key().toString() == "Ctrl+J", "الاختصار الداخلي اتغير: %r" % w.quickSc.key().toString())

    w.close()
    if fails:
        print("FAIL")
        for f in fails:
            print(" -", f)
        return 1
    print("OK: حالة الاختصار العام وصلت للشاشة (فشل/نجاح/حقيقي)، والسبب بيبان")
    return 0


sys.exit(main())
