"""check id: N-a119-project-required — A119 على الواجهة الأصلية: من غير مشروع، الأفعال اللي محتاجة مشروع مابتبعتش نداء وبتقول «اعمل مشروع الأول»."""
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


def fake_api(url, payload=None, timeout=0):
    calls.append({"url": url, "payload": payload})
    return {"ok": True, "items": []}


zn.api = fake_api
w = zn.MainWindow()
w.current_project = ""
w.show()
app.processEvents()

# 1) توليد المواصفات من غير مشروع: سطر عربي واضح ومفيش نداء
calls.clear()
w.spec_generate()
app.processEvents()
if calls:
    fails.append("من غير مشروع لسه بيبعت نداءات: %r" % (calls,))
if "اعمل مشروع الأول" not in w.spec.actMsg.text():
    fails.append("السطر مش بيقول «اعمل مشروع الأول»: %r" % w.spec.actMsg.text())

# 2) أزرار المواصفات معطّلة بصريًا من غير مشروع/موافقة (render هو اللي بيحسب الحالة)
try:
    w.spec.render(False, False)
    app.processEvents()
except Exception as e:  # noqa: BLE001
    fails.append("render في صفحة المواصفات رمت استثناء: %s" % e)
if hasattr(w.spec, "approveBtn") and w.spec.approveBtn.isEnabled():
    fails.append("زرار الموافقة مفعّل من غير مشروع")
if hasattr(w.spec, "planBtn") and w.spec.planBtn.isEnabled():
    fails.append("زرار الخطة مفعّل من غير موافقة")

if fails:
    for f in fails:
        print("FAIL " + f)
    sys.exit(1)
print("PASS A119: من غير مشروع مفيش نداء، والسطر بيقول «اعمل مشروع الأول»، والأزرار معطّلة")
