"""غلاف الزرار: أي دوسة لازم يبان لها رد على الشاشة في 5 ثواني.

الاختبار بيمسك:
1) لو الصفحة ما اتغيرتش بعد 5 ثواني، بيتكتب سطر حالة ظاهر في الصفحة نفسها.
2) بعد 15 ثانية الرسالة بتتغيّر وتقول إن مفيش رد والمهلة.
3) لو الصفحة اتغيرت فعلاً، الغلاف مابيكتبش أي حاجة (مفيش رسالة كدّابة).
"""
import importlib.util
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")

from PySide6.QtWidgets import QApplication, QLabel, QPushButton

app = QApplication.instance() or QApplication(sys.argv[:1])
spec = importlib.util.spec_from_file_location("zaynox_native", SRC)
zn = importlib.util.module_from_spec(spec)
sys.modules["zaynox_native"] = zn
spec.loader.exec_module(zn)

fails = []
w = zn.MainWindow()
w.show()
app.processEvents()
pg = w.stack.currentWidget()
btn = QPushButton("زرار تجريبي")
pg.layout().addWidget(btn)
app.processEvents()

before = w._page_text(pg)
w._slow_button(pg, "زرار تجريبي", before, 5)
app.processEvents()
lab = w.action_status(pg)
if "جاري التنفيذ" not in lab.text():
    fails.append("مفيش سطر «جاري التنفيذ» بعد 5 ثواني: %r" % lab.text())
if lab.text() not in w._page_text(pg):
    fails.append("سطر الحالة مش ظاهر جوه نص الصفحة")

w._slow_button(pg, "زرار تجريبي", before, 15)
app.processEvents()
if "15 ثانية" not in lab.text():
    fails.append("رسالة الـ15 ثانية مش ظاهرة: %r" % lab.text())

# لو الصفحة اتغيرت، الغلاف مايكتبش حاجة
lab.setText("")
before2 = w._page_text(pg)
marker = QLabel("حاجة ظهرت خلاص")
pg.layout().addWidget(marker)
app.processEvents()
w._slow_button(pg, "زرار تجريبي", before2, 5)
app.processEvents()
if lab.text():
    fails.append("الغلاف كتب رسالة رغم إن الصفحة اتغيرت: %r" % lab.text())

if fails:
    print("FAIL")
    for f in fails:
        print("  -", f)
    sys.exit(1)
print("ok: الغلاف بيكتب رد ظاهر في 5 و15 ثانية، وبيسكت لو الصفحة اتغيرت")
