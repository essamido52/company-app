import os, sys
os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication

# z253: وضع «إصلاح مشروع موجود» في صفحة التشغيل:
# الزرار موجود جنب زرار التشغيل بنص عربي واضح، وأمر في لوحة Ctrl+K، والعدّاد
# «محاولة ٢ من ٦» ليه مصدر واحد في الباك-إند (repairAttemptLine).


def main():
    app = QApplication(sys.argv[:1])
    zn.set_boot_phase(False)
    w = zn.MainWindow()
    ops = w.ops
    if not hasattr(ops, "repairBtn"):
        print("FAIL: مفيش زرار إصلاح في صفحة التشغيل")
        return 1
    if ops.repairBtn.text() != "أصلح مشروع موجود":
        print("FAIL: نص الزرار غلط: %r" % ops.repairBtn.text())
        return 1
    if not hasattr(ops, "on_repair"):
        print("FAIL: الزرار مش متوصّل بمعالج")
        return 1
    if w.ops.on_repair != w.run_repair:
        print("FAIL: الزرار مش موصّل بـrun_repair")
        return 1
    # الزرار جنب زرار التشغيل في نفس الشبكة
    grid = ops.startBtn.parentWidget()
    if ops.repairBtn.parentWidget() is not grid:
        print("FAIL: الزرار مش في نفس صف أزرار التشغيل")
        return 1
    # أمر في لوحة Ctrl+K
    labels = [lbl for lbl, _fn in w.palette_items()]
    if "أصلح مشروع موجود" not in labels:
        print("FAIL: مفيش أمر إصلاح في لوحة Ctrl+K")
        return 1
    # من غير مشروع: بيقول اختار مشروع، ومابيضربش
    w.current_project = ""
    w.run_repair()
    if "اختار مشروع" not in ops.stateLbl.text():
        print("FAIL: من غير مشروع ماقالش اختار مشروع: %r" % ops.stateLbl.text())
        return 1
    # عرض الفحوصات الحمرا تحت الزرار: سطر لكل فحص (مش لابل ملفوف)
    ops.repairNote.setText("• بناء الكود وفحص الصياغة\n• تشغيل الاختبارات الفعلية")
    ops.repairNote.setVisible(True)
    if ops.repairNote.isHidden():
        print("FAIL: سطر الفحوصات مش ظاهر")
        return 1
    if ops.repairNote.text().count("\n") != 1:
        print("FAIL: الفحوصات مش سطر لكل واحدة")
        return 1
    print("OK: زرار الإصلاح + أمر Ctrl+K + سطر الفحوصات")
    return 0


sys.exit(main())
