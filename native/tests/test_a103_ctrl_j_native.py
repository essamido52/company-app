"""check id: N-a103-ctrl-j — A103 على الواجهة الأصلية: Ctrl+J مسجّل على النافذة، وبيودّي لصفحة الشات ويبعت /api/quickask/open."""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, HERE)

import zaynox_native as zn  # noqa: E402
from PySide6.QtGui import QKeySequence, QShortcut  # noqa: E402
from PySide6.QtWidgets import QApplication  # noqa: E402

app = QApplication.instance() or QApplication(sys.argv[:1])
fails = []
calls = []


def fake_api(url, payload=None, timeout=0):
    calls.append({"url": url, "payload": payload})
    return {"ok": True}


zn.api = fake_api
w = zn.MainWindow()
w.show()
app.processEvents()

# 1) الاختصار نفسه مسجّل على النافذة بمفتاح Ctrl+J
keys = []
for sc in w.findChildren(QShortcut):
    keys.append(sc.key().toString())
if "Ctrl+J" not in keys:
    fails.append("مفيش QShortcut على Ctrl+J، اللي موجود: %r" % (keys,))

# 2) تشغيل الاختصار فعلًا بيغيّر الصفحة ويبعت النداء
w.goto("home")
app.processEvents()
calls.clear()
for sc in w.findChildren(QShortcut):
    if sc.key().toString() == "Ctrl+J":
        sc.activated.emit()
        break
app.processEvents()
if not calls or calls[0]["url"] != "/api/quickask/open":
    fails.append("الاختصار مابعتش /api/quickask/open، النداءات: %r" % (calls,))
if w.stack.currentWidget() is not w.chat:
    fails.append("الاختصار ماوصلش لصفحة الشات")

if fails:
    for f in fails:
        print("FAIL " + f)
    sys.exit(1)
print("PASS A103: Ctrl+J موجود، وبيوصل للشات ويبعت /api/quickask/open")
