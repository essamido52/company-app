"""«بيفحص كل: 0 دقايق» ممنوع.

المحفوظ لو كان صفر (أو أي رقم مش من الاختيارات) لازم يظهر كالافتراضي ٦٠،
والاختيارات نفسها لازم يكون فيها ٦٠.
"""
import os
import re
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, HERE)

import zaynox_native as zn  # noqa: E402
from PySide6.QtWidgets import QApplication  # noqa: E402

app = QApplication.instance() or QApplication(sys.argv[:1])
fails = []

if 60 not in zn.EVERY_CHOICES:
    fails.append("٦٠ دقيقة مش موجود في الاختيارات: %r" % (zn.EVERY_CHOICES,))

for raw, want in ((0, 5), ("0", 5), (None, 5), ("", 5), (-5, 5), (7, 5),
                  (5, 5), (15, 15), (30, 30), (60, 60), ("15", 15)):
    got = zn._every_minutes(raw)
    if got != want:
        fails.append("_every_minutes(%r) = %r، المفروض %r" % (raw, got, want))

page = zn.SettingsPage()
page.resize(1044, 740)
page.show()
for raw in (0, "0", None):
    page.render({"info": {"repo": "essamido52/company-app", "check_every": raw,
                          "check_mode": "feed", "current": "native-win-65",
                          "checked_at": "21:20:04"}}, {}, {})
    app.processEvents()
    if page.everyBox.currentData() not in (5, 15, 30, 60):
        fails.append("الـcombobox واقف على %r" % (page.everyBox.currentData(),))
    if page.everyBox.currentData() == 0:
        fails.append("الـcombobox قبل صفر")
    txt = page.modeLbl.text()
    if re.search(r"(?<!\d)0 (دقايق|دقيقة)", txt):
        fails.append("الليبل بيقول صفر: %r" % txt)
    if "5 دقايق" not in txt:
        fails.append("الليبل مش بيقول الافتراضي ٥: %r" % txt)

page.close()
if fails:
    print("FAIL")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("PASS")
