"""زرار «صدّر المحادثة»: لازم يصدّر فعلًا، ولازم الدوسة يبان لها أثر.

الزرار كان بيرجع من غير أي كلام لما مفيش مشروع مختار، فالمراجعة شافته
كإنه «دوس ومفيش أثر». الاختبار بيمسك التلات حالات:
1) مفيش مشروع: سطر ظاهر بيقول الحاجة الناقصة (مش رجوع صامت).
2) فيه مشروع: السطر فيه مكان الملف اللي اتكتب وعدد الرسايل.
3) السيرفر رفض: سطر فشل بالسبب والخطوة الجاية، من غير مسار endpoint ولا رقم HTTP.
"""
import importlib.util
import os
import sys
import time

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")

from PySide6.QtWidgets import QApplication, QPushButton

app = QApplication.instance() or QApplication(sys.argv[:1])
spec = importlib.util.spec_from_file_location("zaynox_native", SRC)
zn = importlib.util.module_from_spec(spec)
sys.modules["zaynox_native"] = zn
spec.loader.exec_module(zn)

fails = []
w = zn.MainWindow()
w.show()
w.goto("chat")
app.processEvents()

btn = None
for b in w.chat.findChildren(QPushButton):
    if "صدّر المحادثة" in (b.text() or ""):
        btn = b
if btn is None:
    print("FAIL: زرار التصدير مش موجود في صفحة الشات")
    raise SystemExit(1)

real_api = zn.api


def click_and_text():
    """بيدوس ويقرا نص الصفحة بعد الدوس (نفس اللي المراجعة بتقيسه)."""
    before = w._page_text(w.chat)
    btn.click()
    app.processEvents()
    after = w._page_text(w.chat)
    return before, after


# 1) مفيش مشروع مختار ولا في القايمة: لازم سطر، مش رجوع صامت
w.current_project = None
w.chat.projBox.clear()
before, after = click_and_text()
if after == before:
    fails.append("الدوسة من غير مشروع مالهاش أي أثر على الشاشة (رجوع صامت)")
if "مشروع" not in w.chat.errLine.text():
    fails.append("السطر مش بيقول إن المشروع هو الناقص: %r" % w.chat.errLine.text())

# 2) فيه مشروع: بيتصدّر، والسطر فيه المكان وعدد الرسايل
w.current_project = "zaynox"
zn.api = lambda path, payload=None, timeout=None: {
    "path": "/tmp/zaynox/projects/zaynox/chat-export.md", "messages": 7}
before, after = click_and_text()
txt = w.chat.errLine.text()
if "/tmp/zaynox/projects/zaynox/chat-export.md" not in txt:
    fails.append("السطر مش فيه مكان الملف: %r" % txt)
if "7" not in txt:
    fails.append("السطر مش فيه عدد الرسايل: %r" % txt)
if after == before:
    fails.append("نجاح التصدير مش ظاهر في نص الصفحة")

# 3) السيرفر رفض: سبب وخطوة جاية، من غير مسار endpoint ولا رقم HTTP
zn.LAST_ERROR.update({"path": "/api/chat/export", "status": 500, "text": "المشروع مش موجود"})
zn.api = lambda path, payload=None, timeout=None: {}
before, after = click_and_text()
txt = w.chat.errLine.text()
if "فشل" not in txt:
    fails.append("سطر الفشل مش بيقول إنه فشل: %r" % txt)
if "/api/" in txt or "500" in txt:
    fails.append("السطر فيه مسار endpoint أو رقم HTTP: %r" % txt)
if "الخطوة الجاية" not in txt:
    fails.append("السطر مش بيقول الخطوة الجاية: %r" % txt)

# 4) دوسة تانية على نفس المشروع: السطر بيتغيّر، لأن المراجعة بتقيس «حصل حاجة؟»
first = w.chat.errLine.text()
w.current_project = "zaynox"
zn.api = lambda path, payload=None, timeout=None: {
    "path": "/tmp/zaynox/projects/zaynox/chat-export.md", "messages": 7}
time.sleep(1.1)
btn.click()
app.processEvents()
if w.chat.errLine.text() == first:
    fails.append("الدوسة التانية مالهاش أثر ظاهر: نفس السطر بالحرف %r" % first)

zn.api = real_api

if fails:
    for f in fails:
        print("FAIL:", f)
    raise SystemExit(1)
print("ok: تصدير المحادثة بيسيب أثر في التلات حالات")
