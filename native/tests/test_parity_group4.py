"""169: لوحة أوامر Ctrl+K — كل عنصر بيعمل حاجة، والاختصارات من /api/d/shortcuts."""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, HERE)

import zaynox_native as zn  # noqa: E402
from PySide6.QtWidgets import QApplication, QDialog, QListWidget, QLineEdit  # noqa: E402

app = QApplication.instance() or QApplication(sys.argv[:1])
fails = []

zn.api = lambda path, payload=None, *a, **k: (
    {"ok": True, "shortcuts": [{"id": "search", "keys": "Ctrl+K", "desc": "بحث سريع"}], "conflicts": []}
    if path.startswith("/api/d/shortcuts") else {})
zn.LAST_ERROR = {"status": 0, "text": ""}

w = zn.MainWindow()
w.resize(1044, 720)
w.show()
w.apply_theme("نهار Day")
for _ in range(6):
    app.processEvents()

if w.palSc.key().toString() != "Ctrl+K":
    fails.append("169: الاختصار مش Ctrl+K (%s)" % w.palSc.key().toString())
if w.quickSc.key().toString() != "Ctrl+J":
    fails.append("169: Ctrl+J (السؤال السريع) لازم يفضل زي ما هو")

items = w.palette_items()
labels = [l for l, _f in items]
for want in ("الرئيسية", "الشات", "الإعدادات", "مشروع جديد", "استورد فولدر كمشروع",
             "قارن مشروعين", "اقترح أفكار مشاريع", "المشروع — الخطة", "الإعدادات — الموديلات"):
    if want not in labels:
        fails.append("169: %s مش في اللوحة" % want)
if len(items) < 20:
    fails.append("169: اللوحة ناقصة (%d عنصر)" % len(items))
if not all(callable(f) for _l, f in items):
    fails.append("169: فيه عنصر من غير فعل")

# الفتح: البحث بيفلتر، والاختصارات من السيرفر ظاهرة
zn.QDialog.exec = lambda self: (self.show(), app.processEvents(), 0)[-1]
# بنضغط الاختصار نفسه اللي البرنامج سجّله، مش بننادي الدالة على طول
w.palSc.activated.emit()
for _ in range(4):
    app.processEvents()
dlg = [d for d in w.findChildren(QDialog)][-1]
lst = dlg.findChild(QListWidget)
srch = dlg.findChild(QLineEdit)
if lst is None or srch is None:
    fails.append("169: اللوحة مفيها قايمة أو خانة بحث")
else:
    if lst.count() != len(items):
        fails.append("169: عدد عناصر اللوحة مش مطابق (%d)" % lst.count())
    srch.setText("خطة")
    for _ in range(3):
        app.processEvents()
    if [lst.item(i).text() for i in range(lst.count())] != ["المشروع — الخطة"]:
        fails.append("169: الفلترة مش شغالة")
    srch.setText("")
    for _ in range(3):
        app.processEvents()
hint = [l.text() for l in dlg.findChildren(zn.QLabel) if "Ctrl+K" in l.text()]
if not hint:
    fails.append("169: اختصارات السيرفر مش معروضة")

w.close()
if fails:
    print("FAIL")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("PASS")
