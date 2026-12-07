"""القايمة لازم تتعرّف للأتمتة وقارئ الشاشة: اسم مقروء + id لاتيني ثابت.

الأداة اللي بتشغّل الـexe على ويندوز كانت بتشوف زرار واحد بس في القايمة، فمش قادرة
تدوس على أي قسم. الحل: كل صف عنده accessibleName = نصه العربي، وobjectName لاتيني
ثابت (nav-...)، وكل زرار في الصفحات عنده اسم مقروء.
"""
import os
import re
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, HERE)

import zaynox_native as zn  # noqa: E402
from PySide6.QtWidgets import QApplication, QAbstractButton  # noqa: E402

app = QApplication.instance() or QApplication(sys.argv[:1])
fails = []
LATIN_ID = re.compile(r"^[a-z0-9][a-z0-9-]*$")

w = zn.MainWindow()
w.resize(1044, 740)
w.show()
w.apply_theme("نهار Day")
for _ in range(6):
    app.processEvents()

sb = w.sidebar
labels = dict(zn.NAV_LABELS)
seen_ids = set()
rows = 0
for gname, g in sb.groups.items():
    head = g["head"]
    if not head.accessibleName().strip():
        fails.append("عنوان المجموعة %r مالوش accessible name" % gname)
    elif gname not in head.accessibleName():
        fails.append("accessible name بتاع المجموعة مش اسمه: %r" % head.accessibleName())
    for b, key in zip(g["items"], g["keys"]):
        rows += 1
        oid = b.objectName()
        if not oid or not LATIN_ID.match(oid):
            fails.append("%s: objectName مش لاتيني ثابت: %r" % (key, oid))
        if oid in seen_ids:
            fails.append("objectName مكرر: %r" % oid)
        seen_ids.add(oid)
        if b.accessibleName().strip() != labels[key]:
            fails.append("%s: accessible name %r مش النص الظاهر %r" % (key, b.accessibleName(), labels[key]))
        if b.text().strip() != labels[key]:
            fails.append("%s: النص الظاهر اتغير: %r" % (key, b.text()))

if rows != len(labels):
    fails.append("عدد صفوف القايمة %d مش %d" % (rows, len(labels)))
if len(seen_ids) != rows:
    fails.append("فيه ids مكررة في القايمة")

nameless = []
for key, pg in w.pages.items():
    for b in pg.findChildren(QAbstractButton):
        if b.isVisible() and not b.accessibleName().strip():
            nameless.append((key, b.objectName() or b.__class__.__name__, b.text()[:20]))
if nameless:
    fails.append("زرار ظاهر بلا accessible name: %r" % (nameless[:5],))

btn = sb.nav["mktch"]
if btn.objectName() != "nav-marketing-channels":
    fails.append("id بتاع قنوات التسويق مش nav-marketing-channels: %r" % btn.objectName())
btn.click()
for _ in range(3):
    app.processEvents()
if w.stack.currentWidget() is not w.pages["mktch"]:
    fails.append("الدوس على صف قنوات التسويق مفتحش الصفحة")

w.close()
if fails:
    print("FAIL")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("PASS")
