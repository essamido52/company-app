"""أزرار التثبيت في صفحة العدة: نص فريد لكل أداة، وأثر مرئي فوري على الشاشة.

الفحص كان بيدوس على 8 أزرار كلهم «ثبّت» ومش شايف أي أثر — التثبيت كان بيكتب في
الكونسول بس، والكونسول مش ظاهر في نسخة الـexe.
"""
import os
import sys
import time

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, HERE)

import zaynox_native as zn  # noqa: E402
from PySide6.QtWidgets import QApplication, QPushButton, QLabel  # noqa: E402

app = QApplication.instance() or QApplication(sys.argv[:1])
fails = []

installers = [
    {"id": "ffmpeg", "name": "ffmpeg", "category": "media", "license": "LGPL",
     "note": "تحويل الصوت والفيديو", "available": True, "installed": False, "needs_admin": False},
    {"id": "git", "name": "Git", "category": "dev", "license": "GPL",
     "note": "نظام النسخ", "available": True, "installed": False, "needs_admin": False},
]

page = zn.KitPage()
page.resize(1044, 740)
page.show()
app.processEvents()
page._hint = "بيثبّت الأداة دي على الجهاز"
page.render_installers(installers)
app.processEvents()

btns = [b for b in page.findChildren(QPushButton) if b.text().startswith("ثبّت")]
texts = [b.text() for b in btns]
if len(btns) != 2:
    fails.append("عدد أزرار التثبيت %d بدل 2" % len(btns))
if len(set(texts)) != len(texts):
    fails.append("فيه أزرار بنفس النص: %r" % texts)
for t, inst in zip(texts, installers):
    if inst["name"] not in t:
        fails.append("نص الزرار %r مش فيه اسم الأداة %r" % (t, inst["name"]))

# التثبيت: أثر مرئي فوري وبعدين نتيجة
calls = []


def fake_api(path, payload=None, timeout=5, port=None):
    calls.append(path)
    if "/api/installers/run" in path:
        time.sleep(0.3)
        return {"message": "تم التثبيت في C:\\tools\\ffmpeg"}
    if "/api/installers" in path:
        return {"installers": [dict(installers[0], installed=True), installers[1]]}
    return {}


zn.api = fake_api
first = btns[0]
first.click()
app.processEvents()
labels = [l.text() for l in page.findChildren(QLabel)]
if not any("جاري تثبيت" in l for l in labels):
    fails.append("مفيش سطر حالة فوري وقت التثبيت: %r" % [l for l in labels if l.strip()][:6])
if first.isEnabled():
    fails.append("الزرار لسه شغال وقت التثبيت — لازم يتقفل")

deadline = time.time() + 5
while time.time() < deadline:
    app.processEvents()
    labels = [l.text() for l in page.findChildren(QLabel)]
    if any(l.startswith("اتثبت") for l in labels):
        break
    time.sleep(0.05)
if not any(l.startswith("اتثبت") for l in labels):
    fails.append("مفيش نتيجة ظاهرة بعد التثبيت: %r" % [l for l in labels if l.strip()][:8])

if fails:
    print("FAIL")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("PASS")
