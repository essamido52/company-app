"""check id: N-a99-ratings — A99 على الواجهة الأصلية: كارت التقييم موجود، والضغط عليه بيبعت التقييم للمسار الحقيقي."""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, HERE)

import zaynox_native as zn  # noqa: E402
from PySide6.QtWidgets import QApplication  # noqa: E402

app = QApplication.instance() or QApplication(sys.argv[:1])
fails = []

calls = []


def fake_api(url, payload=None, timeout=0):
    calls.append({"url": url, "payload": payload})
    return {"ok": True}


zn.api = fake_api

# 1) الكارت نفسه على صفحة الشات: نجوم + خانة ملاحظة + زرار
chat = zn.ChatPage()
chat.show()
app.processEvents()
for name in ("rateBox", "rateNote", "rateBtn"):
    if not hasattr(chat, name):
        fails.append("صفحة الشات مافيهاش " + name)

# 2) الزرار بيبعت اللي اتكتب فعلًا، مش قيمة ثابتة
got = []
chat.on_rate = lambda rating, note: got.append((rating, note))
if hasattr(chat, "rateBox") and chat.rateBox.count() == 0:
    chat.rateBox.addItem("5")
chat.rateBox.setCurrentText("5")
chat.rateNote.setText("الرد كان واضح")
chat.rateBtn.click()
app.processEvents()
if got != [(5, "الرد كان واضح")]:
    fails.append("الزرار بعت %r بدل (5, 'الرد كان واضح')" % (got,))

# 3) النافذة بتوصل الكارت بمسار السيرفر الحقيقي /api/feedback
calls.clear()
w = zn.MainWindow()
if not callable(getattr(w.chat, "on_rate", None)):
    fails.append("on_rate مش موصول في النافذة")
else:
    w.chat.on_rate(4, "ملاحظة من الفحص")
    fb = [c for c in calls if c["url"] == "/api/feedback"]
    if not fb:
        fails.append("مفيش نداء /api/feedback، النداءات: %r" % (calls,))
    elif (fb[0]["payload"] or {}).get("rating") != 4 or (fb[0]["payload"] or {}).get("note") != "ملاحظة من الفحص":
        fails.append("الحمولة غلط: %r" % (fb[0]["payload"],))

if fails:
    for f in fails:
        print("FAIL " + f)
    sys.exit(1)
print("PASS A99: كارت التقييم بيبعت (5,'الرد كان واضح') والنافذة موصّلة بـ/api/feedback")
