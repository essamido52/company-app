"""150: وضع الشرح المبسّط — مقفول افتراضيًا، والحالة من /api/simple-mode."""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, HERE)

import zaynox_native as zn  # noqa: E402
from PySide6.QtWidgets import QApplication  # noqa: E402

app = QApplication.instance() or QApplication(sys.argv[:1])
fails = []
calls = []
state = {"on": False}
NOTE = "بيأثر على ردود الشات بس. المواصفات والخطة والكود زي ما هما."


def fake_api(path, payload=None, *a, **k):
    calls.append((path, payload))
    if path.startswith("/api/simple-mode"):
        if isinstance(payload, dict):
            state["on"] = bool(payload.get("on"))
        return {"ok": True, "on": state["on"], "note": NOTE}
    return {}


zn.api = fake_api
zn.LAST_ERROR = {"status": 0, "text": ""}

w = zn.MainWindow()
w.resize(1044, 720)
w.show()
w.apply_theme("نهار Day")
for _ in range(6):
    app.processEvents()

sett = w.sett
if not sett.simpleChk.isChecked():
    pass
else:
    fails.append("150: الوضع لازم يبدأ مقفول")

sett.render_simple({"on": False, "note": NOTE})
if sett.simpleChk.isChecked():
    fails.append("150: القفل مش معروض")
if "مقفول" not in sett.simpleNote.text():
    fails.append("150: حالة القفل مش مكتوبة")

sett.simpleChk.setChecked(True)
sent = [c for c in calls if c[0] == "/api/simple-mode" and isinstance(c[1], dict)]
if not sent or sent[-1][1].get("on") is not True:
    fails.append("150: التشغيل مابعتش للسيرفر (%r)" % (sent[-1][1] if sent else None,))
if "شغال" not in sett.simpleNote.text():
    fails.append("150: حالة التشغيل مش معروضة")
if NOTE not in sett.simpleNote.text():
    fails.append("150: ملاحظة السيرفر مش معروضة")

# الشاشة بتتبع السيرفر لو الرد قال حاجة تانية
sett.render_simple({"on": False, "note": NOTE})
if sett.simpleChk.isChecked():
    fails.append("150: الشاشة مش بتتبع السيرفر")

w.close()
if fails:
    print("FAIL")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("PASS")
