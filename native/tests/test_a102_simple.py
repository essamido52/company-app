"""A102: مفتاح الشرح المبسط — مقفول افتراضيًا، حالته من رد السيرفر، تغييره بيبعت النداء، والفشل بيرجّع الحالة."""
import os, sys
os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from PySide6.QtWidgets import QApplication
import zaynox_native as zn

app = QApplication.instance() or QApplication(sys.argv[:1])
page = zn.SettingsPage()
assert page.simpleChk.isChecked() is False, "المفتاح لازم يكون مقفول افتراضيًا"

seen = []
page.on_simple = lambda on: seen.append(bool(on))
page.simpleChk.setChecked(True)
page.simpleChk.setChecked(False)
assert seen == [True, False], ("التبديل مش بيوصل للسيرفر", seen)

page.render_simple({"on": True, "note": "بيأثر على ردود الشات بس."})
assert page.simpleChk.isChecked() is True, "الحالة الشغالة مش بتترسم"
assert "شغال" in page.simpleNote.text(), page.simpleNote.text()

page.render_simple({"on": False, "note": "بيأثر على ردود الشات بس."})
assert page.simpleChk.isChecked() is False, "الحالة المقفولة مش بترجع"
assert "مقفول" in page.simpleNote.text(), page.simpleNote.text()
print("PASS A102")
