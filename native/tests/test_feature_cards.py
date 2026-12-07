"""19: كل كارت ميزة بيقول الناقص قبل ما يبعت، والنداء بيحصل على خيط عامل."""
import importlib.util
import os
import sys
import threading
import time

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")

from PySide6.QtWidgets import QApplication, QFrame, QLabel, QLineEdit, QPushButton

app = QApplication.instance() or QApplication(sys.argv[:1])
spec = importlib.util.spec_from_file_location("zaynox_native", SRC)
zn = importlib.util.module_from_spec(spec)
sys.modules["zaynox_native"] = zn
spec.loader.exec_module(zn)

calls = []
UI = threading.current_thread().name


def fake_api(url, payload=None, timeout=0):
    calls.append({"url": url, "payload": payload, "thread": threading.current_thread().name})
    time.sleep(0.15)
    return {"ok": True, "url": url}


zn.api = fake_api

page = zn.FeaturePage()
page.show()
app.processEvents()


def card(title_part):
    for f in page.findChildren(QFrame):
        if f.objectName() != "card":
            continue
        labels = [l.text() for l in f.findChildren(QLabel)]
        if any(title_part in t for t in labels):
            box = f.findChild(QLineEdit)
            btn = [b for b in f.findChildren(QPushButton) if b.text() == "نفّذ"][0]
            out = [l for l in f.findChildren(QLabel) if l.objectName() == "projMeta"][0]
            return box, btn, out
    raise AssertionError("مفيش كارت فيه " + title_part)


def click(box, btn, text):
    if box is not None:
        box.setText(text)
    btn.click()
    app.processEvents()


def pump(sec=1.0):
    t0 = time.time()
    while time.time() - t0 < sec:
        app.processEvents()
        time.sleep(0.02)


fails = []
box, btn, out = card("إعادة تسمية")

calls.clear()
click(box, btn, "")
if "محتاج اسمين" not in out.text() or calls:
    fails.append("rename فاضي: المفروض رسالة ناقص ومن غير نداء، كان %r / %d نداء" % (out.text(), len(calls)))

calls.clear()
click(box, btn, "demo")
if "محتاج اسمين" not in out.text() or calls:
    fails.append("rename باسم واحد: المفروض يرفض، كان %r / %d نداء" % (out.text(), len(calls)))

calls.clear()
click(box, btn, "demo,demo")
if "زي بعض" not in out.text() or calls:
    fails.append("rename بنفس الاسم: المفروض يرفض، كان %r / %d نداء" % (out.text(), len(calls)))

calls.clear()
click(box, btn, "demo,demo2")
if "جاري التنفيذ" not in out.text():
    fails.append("rename صحيح: لازم يقول جاري التنفيذ على طول، كان %r" % out.text())
pump(1.0)
if len(calls) != 1:
    fails.append("rename صحيح: المفروض نداء واحد، كان %d" % len(calls))
else:
    c = calls[0]
    if c["payload"] != {"old": "demo", "new": "demo2"}:
        fails.append("rename payload غلط: %r" % (c["payload"],))
    if c["thread"] == UI:
        fails.append("النداء اتنفذ على خيط الواجهة: %r" % c["thread"])
if '"ok"' not in out.text():
    fails.append("نتيجة السيرفر مش ظاهرة بعد النداء: %r" % out.text())

box2, btn2, out2 = card("صفحة النتيجة")
calls.clear()
click(box2, btn2, "")
if "محتاج" not in out2.text() or calls:
    fails.append("كارت محتاج اسم مشروع: المفروض يرفض الفاضي، كان %r / %d نداء" % (out2.text(), len(calls)))

box3, btn3, out3 = card("الأدوات السريعة")
calls.clear()
click(box3, btn3, "")
pump(1.0)
if len(calls) != 1:
    fails.append("كارت مش محتاج إدخال: المفروض ينادي على طول، كان %d" % len(calls))

if fails:
    print("FAIL")
    for f in fails:
        print("  -", f)
    sys.exit(1)
print("ok: الرفض قبل الإرسال، النداء على خيط عامل، والنتيجة بترجع للكارت")
