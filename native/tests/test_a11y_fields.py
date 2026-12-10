"""أسماء ثابتة لخانات معينة عشان UI Automation على ويندوز يكتب فيها.

المطلوب: اسم واضح على خانة مسار النسخة الاحتياطية، وخانات البحث، وخانة اسم
المشروع. وممنوع خالص أي اسم أو قيمة على خانات المفاتيح وكلمات السر: الاسم على
خانة سر معناه إن السر بيبان للأتمتة وقارئ الشاشة.
"""
import os
import sys
from pathlib import Path

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

from PySide6.QtWidgets import QApplication, QLineEdit, QPushButton

import zaynox_native as zn

app = QApplication.instance() or QApplication(sys.argv[:1])
w = zn.MainWindow()
w.apply_theme("نهار Day")
for _ in range(6):
    app.processEvents()

fails = []

# صفحة التشغيل بتبني كارت «أدوات المشروع» وقت الرندر، فبنرندرها قبل القياس
w.ops.render([], "", {"accepted": 0, "total": 0}, [], [])
for _ in range(4):
    app.processEvents()

# 1) الخانات المطلوبة: اسم ثابت ومفهوم
WANT = (
    ("driveIn", "مسار النسخة الاحتياطية"),
    ("searchIn", "البحث في المحادثة"),
    ("projSearch", "البحث في ملفات المشروع"),
    ("lq", "البحث في قاعدة المعرفة"),
)
for attr, want in WANT:
    holder = None
    for pg in w.pages.values():
        if hasattr(pg, attr):
            holder = getattr(pg, attr)
            break
    if holder is None:
        fails.append("%s: الخانة مش موجودة في أي صفحة" % attr)
        continue
    got = (holder.accessibleName() or "").strip()
    if got != want:
        fails.append("%s: الاسم %r مش %r" % (attr, got, want))

# خانة البحث في الموديلات بتتبني وقت الرندر
w.models.render({"providers": [], "accounts": []})
for _ in range(4):
    app.processEvents()
_box = getattr(w.models, "_searchBox", None)
if _box is None:
    fails.append("البحث عن مزود: الخانة مش موجودة بعد الرندر")
elif (_box.accessibleName() or "").strip() != "البحث عن مزود":
    fails.append("البحث عن مزود: الاسم %r" % (_box.accessibleName(),))

# 2) خانات المفاتيح وكلمات السر: ممنوع اسم
secret = [e for e in w.findChildren(QLineEdit) if e.echoMode() == QLineEdit.Password]
if len(secret) < 2:
    fails.append("متوقعتش أقل من خانتين سر في النافذة، لقيت %d" % len(secret))
for e in secret:
    if (e.accessibleName() or "").strip():
        fails.append("خانة سر %s ليها اسم %r — الاسم بيكشف الخانة للأتمتة"
                     % (e.objectName() or "?", e.accessibleName()))
key_in = getattr(w.models, "keyIn", None)
if key_in is None:
    fails.append("خانة مفتاح المزود مش موجودة")
elif (key_in.accessibleName() or "").strip():
    fails.append("خانة مفتاح المزود ليها اسم %r" % (key_in.accessibleName(),))

# 3) ديالوج اسم المشروع: نفس الديالوج، والخانة ليها اسم، والأزرار زي ما هي
dlg = zn._ask_dialog(w, "مشروع جديد", "اسم المشروع (عربي أو إنجليزي):")
le = dlg.findChild(QLineEdit)
if le is None:
    fails.append("ديالوج اسم المشروع مالوش خانة كتابة")
elif (le.accessibleName() or "").strip() != "اسم المشروع":
    fails.append("ديالوج اسم المشروع: اسم الخانة %r" % (le.accessibleName(),))
dlg.show()
for _ in range(6):
    app.processEvents()
btns = [b for b in dlg.findChildren(QPushButton) if b.isVisible()]
if len(btns) != 2:
    fails.append("ديالوج اسم المشروع: أزراره %d مش زرارين زي getText" % len(btns))
if dlg.textValue() != "":
    fails.append("ديالوج اسم المشروع: الخانة مش فاضية زي getText")
dlg.close()
dlg.deleteLater()

# 4) السلوك ما اتغيّرش: الخانة اللي كانت بتاخد الكتابة لسه هي نفسها
if not getattr(w.sett, "driveIn", None).isEnabled():
    fails.append("خانة مسار النسخة الاحتياطية بقت معطلة")

w.close()
if fails:
    print("فشل:")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("ناجح: الأسماء على الخانات المطلوبة، ومفيش اسم على أي خانة سر")
