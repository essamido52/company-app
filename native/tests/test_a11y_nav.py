"""القايمة لازم تتعرّف للأتمتة وقارئ الشاشة: اسم مقروء + id لاتيني ثابت.

الأداة اللي بتشغّل الـexe على ويندوز كانت بتشوف زرار واحد بس في القايمة، فمش قادرة
تدوس على أي قسم. الحل: كل صف عنده accessibleName = نصه العربي، وobjectName لاتيني
ثابت (nav-...)، وكل زرار في الصفحات عنده اسم مقروء.

بعد التقسيمة: القايمة 7 صفوف مسطحة، صف لكل صفحة، والـid بيتطابق مع الـslug.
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
for key, _label in zn.NAV_FLAT:
    b = sb.nav.get(key)
    if b is None:
        fails.append("%s: مفيش صف في القايمة" % key)
        continue
    rows += 1
    oid = b.objectName()
    if not oid or not LATIN_ID.match(oid):
        fails.append("%s: objectName مش لاتيني ثابت: %r" % (key, oid))
    if oid != "nav-" + zn.NAV_SLUGS.get(key, key):
        fails.append("%s: objectName %r مش nav-%s" % (key, oid, zn.NAV_SLUGS.get(key, key)))
    if oid in seen_ids:
        fails.append("objectName مكرر: %r" % oid)
    seen_ids.add(oid)
    if b.accessibleName().strip() != labels[key]:
        fails.append("%s: accessible name %r مش النص الظاهر %r" % (key, b.accessibleName(), labels[key]))
    if b.text().strip() != labels[key]:
        fails.append("%s: النص الظاهر اتغير: %r" % (key, b.text()))
    if not b.isVisible():
        fails.append("%s: الصف مش ظاهر" % key)

if rows != len(labels):
    fails.append("عدد صفوف القايمة %d مش %d" % (rows, len(labels)))
if len(seen_ids) != rows:
    fails.append("فيه ids مكررة في القايمة")

# كل قسم جوه الصفحات ليه عنوان مكتوب (قارئ الشاشة يقرأ اسم القسم)
for pkey, _title, sections in zn.NAV_SECTIONS:
    for _old, stitle, _sub in sections:
        if not stitle.strip():
            fails.append("%s: قسم من غير عنوان" % pkey)

nameless = []
for key, pg in w.pages.items():
    for b in pg.findChildren(QAbstractButton):
        if b.isVisible() and not b.accessibleName().strip():
            nameless.append((key, b.objectName() or b.__class__.__name__, b.text()[:20]))
if nameless:
    fails.append("زرار ظاهر بلا accessible name: %r" % (nameless[:5],))

btn = sb.nav["marketing"]
if btn.objectName() != "nav-marketing":
    fails.append("id بتاع صفحة التسويق مش nav-marketing: %r" % btn.objectName())
btn.click()
for _ in range(3):
    app.processEvents()
if w.stack.currentWidget() is not w.nav_pages["marketing"]:
    fails.append("الدوس على صف التسويق مفتحش صفحة التسويق")
if "mktch" not in w.page_alias or w.page_alias["mktch"] != "marketing":
    fails.append("قسم قنوات التسويق مش مربوط بصفحة التسويق")

w.close()
if fails:
    print("FAIL")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("PASS")
