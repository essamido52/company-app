"""A105: مفتاح وقت الفراغ — مقفول افتراضيًا، حالته من السيرفر، والنص بيتبع الحالة."""
import os, sys
os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from PySide6.QtWidgets import QApplication
import zaynox_native as zn

app = QApplication.instance() or QApplication(sys.argv[:1])
page = zn.SettingsPage()
assert page.idleSetChk.isChecked() is False, "مفتاح وقت الفراغ لازم يكون مقفول افتراضيًا"

seen = []
page.on_idle_switch = lambda on: seen.append(bool(on))
page.idleSetChk.setChecked(True)
page.idleSetChk.setChecked(False)
assert seen == [True, False], ("التبديل مش بيوصل للسيرفر", seen)

page.render_idle_switch(True)
assert page.idleSetChk.isChecked() is True
assert "شغّال" in page.idleSetNote.text(), page.idleSetNote.text()

page.render_idle_switch(False)
assert page.idleSetChk.isChecked() is False
assert "مقفول" in page.idleSetNote.text(), page.idleSetNote.text()
print("PASS A105")
