"""غلاف الزرار: أي دوسة لازم يبان لها رد على الشاشة في نص ثانية.

الاختبار بيمسك:
1) السطر بيظهر في نفس لحظة الدوس (أقل من 500 مللي) وجنب الزرار اللي اتداس،
   مش فوق الصفحة في أولها.
2) بعد 5 و15 ثانية الرسالة بتتغيّر من غير أرقام مهل مخترعة.
3) لو الصفحة اتغيرت فعلاً، الغلاف مابيكتبش أي حاجة (مفيش رسالة كدّابة).
"""
import importlib.util
import os
import sys
import time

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
# الرد الفوري: الغلاف بيكتب السطر في نفس لحظة الدوس، مش عند 5 ثواني
t0 = time.monotonic()
w._watch_button(btn)
app.processEvents()
dt = time.monotonic() - t0
lab = getattr(btn, "_zxStatus", None)
if lab is None:
    fails.append("مفيش سطر حالة متوصّل بالزرار نفسه")
    lab = w.action_status(pg)
if "جاري التنفيذ" not in lab.text():
    fails.append("مفيش سطر فوري في نفس لحظة الدوس: %r" % lab.text())
if dt > 0.5:
    fails.append("الرد الفوري اتأخر %.3f ثانية (المطلوب أقل من 0.5)" % dt)
if lab is w.action_status(pg):
    fails.append("سطر الحالة لسه فوق الصفحة، مش جنب الزرار")
if lab.text() not in w._page_text(pg):
    fails.append("سطر الحالة مش ظاهر جوه نص الصفحة")

w._slow_button(pg, "زرار تجريبي", before, 5)
app.processEvents()
if "مستني رد" not in lab.text():
    fails.append("رسالة الـ5 ثواني مش ظاهرة: %r" % lab.text())
if any(ch.isdigit() for ch in lab.text()):
    fails.append("السطر فيه رقم مخترع: %r" % lab.text())

w._slow_button(pg, "زرار تجريبي", before, 15)
app.processEvents()
if "لسه بينفذ" not in lab.text():
    fails.append("رسالة الـ15 ثانية مش ظاهرة: %r" % lab.text())
if any(ch.isdigit() for ch in lab.text()):
    fails.append("السطر فيه رقم مخترع: %r" % lab.text())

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
