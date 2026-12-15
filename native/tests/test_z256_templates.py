import os, sys
os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication

# z256: وضع «قوالب»: أمر في Ctrl+K، ونص النتيجة بيقول جاهز/مش جاهز بسببه،
# والخطوات اليدوية بتظهر بعد النجاح بس.


def main():
    app = QApplication(sys.argv[:1])
    zn.set_boot_phase(False)
    w = zn.MainWindow()

    labels = [lbl for lbl, _fn in w.palette_items()]
    if not any("قوالب" in l for l in labels):
        print("FAIL: مفيش أمر قوالب في لوحة Ctrl+K")
        return 1

    # جاهز: الرسالة + الخطوات
    ok = {"ok": True, "ready": True, "message": "القالب اتحط والفحوصات عدّت (13 فحص).",
          "next_steps": ["كلّم @BotFather", "شغّله بـTELEGRAM_BOT_TOKEN"]}
    txt = zn.template_result_text(ok)
    if "الفحوصات عدّت" not in txt:
        print("FAIL: نص النجاح ناقص: %r" % txt)
        return 1
    if "@BotFather" not in txt or "الخطوات اليدوية" not in txt:
        print("FAIL: الخطوات اليدوية مش ظاهرة بعد النجاح: %r" % txt)
        return 1

    # مش جاهز: السبب، ومفيش خطوات
    bad = {"ok": False, "ready": False, "error": "المشروع مش جاهز: بناء الكود فشل"}
    t2 = zn.template_result_text(bad)
    if "مش جاهز" not in t2 or "الخطوات اليدوية" in t2:
        print("FAIL: نص الفشل غلط: %r" % t2)
        return 1

    # من غير رد من الباك-إند
    if "مردّش" not in zn.template_result_text(None):
        print("FAIL: غياب الرد مش متقال")
        return 1

    # من غير مشروع: مابيضربش
    w.current_project = ""
    w.templates_dialog()
    if "اختار مشروع" not in w.ops.stateLbl.text():
        print("FAIL: من غير مشروع ماقالش اختار مشروع")
        return 1
    print("OK: قوالب — أمر + نص جاهز/مش جاهز + خطوات بعد النجاح")
    return 0


sys.exit(main())
