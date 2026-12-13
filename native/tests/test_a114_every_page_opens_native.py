"""check id: N-a114-every-page-opens — A114 على الواجهة الأصلية: كل صفحة في القايمة بتتفتح في النافذة الأصلية من غير استثناء."""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, HERE)

import zaynox_native as zn  # noqa: E402
from PySide6.QtWidgets import QApplication  # noqa: E402

app = QApplication.instance() or QApplication(sys.argv[:1])
zn.api = lambda url, payload=None, timeout=0: {"ok": True, "items": [], "projects": [], "sessions": []}
w = zn.MainWindow()
w.show()
app.processEvents()
fails = []
opened = 0
for key in sorted(zn.NAV_SLUGS):
    try:
        w.goto(key)
        app.processEvents()
        cur = w.stack.currentWidget()
        if cur is None:
            fails.append("صفحة %s مفتحتش (مفيش widget)" % key)
        else:
            opened += 1
    except Exception as e:  # noqa: BLE001
        fails.append("صفحة %s رمت استثناء: %s" % (key, e))
if opened < len(zn.NAV_SLUGS):
    fails.append("اتفتح %d من %d صفحة" % (opened, len(zn.NAV_SLUGS)))
if fails:
    for f in fails:
        print("FAIL " + f)
    sys.exit(1)
print("PASS A114: %d صفحة من القايمة اتفتحوا في النافذة الأصلية" % opened)
