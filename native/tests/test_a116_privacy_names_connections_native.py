"""check id: N-a116-privacy-names-connections — A116 على الواجهة الأصلية: صفحة الإعدادات بتسمّي اللغات اللي بتتفحص والاتصالات الخارجية."""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, HERE)

import zaynox_native as zn  # noqa: E402
from PySide6.QtWidgets import QApplication, QLabel  # noqa: E402

app = QApplication.instance() or QApplication(sys.argv[:1])
zn.api = lambda url, payload=None, timeout=0: {"ok": True}
fails = []
page = zn.SettingsPage()
page.show()
app.processEvents()
text = "\n".join(l.text() for l in page.findChildren(QLabel))
if "الخصوصية" not in text:
    fails.append("مفيش كارت الخصوصية في الإعدادات")
for word in ("Go", "Python", "Node"):
    if word not in text:
        fails.append("اللغات اللي بتتفحص مش مذكورة: ناقص " + word)
for word in ("GitHub",):
    if word not in text:
        fails.append("اتصال التحديث مش مذكور: ناقص " + word)
if fails:
    for f in fails:
        print("FAIL " + f)
    sys.exit(1)
print("PASS A116: كارت الخصوصية بيسمّي Go وPython وNode.js وGitHub")
