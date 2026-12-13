"""A109 على الواجهة الأصلية: «حاول تاني بتوضيح» بيرجّع النقطة مستنية بالتوضيح اللي كتبه المالك."""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, HERE)

import zaynox_native as zn  # noqa: E402
from PySide6.QtWidgets import QApplication, QPushButton  # noqa: E402

app = QApplication.instance() or QApplication(sys.argv[:1])
fails = []
calls = []


def fake_api(url, payload=None, timeout=0):
    calls.append({"url": url, "payload": payload})
    if url == "/api/plan/retry":
        return {"ok": "النقطة رجعت مستنية بالتوضيح"}
    if url.startswith("/api/projects"):
        return []
    return []


zn.api = fake_api

# 1) النقطة الفاشلة عليها زرار الإعادة بالتوضيح
plan = zn.PlanPage()
seen = []
plan.on_retry = lambda n: seen.append(n)
plan.show()
app.processEvents()
try:
    plan.set_items([{"num": 3, "text": "أنشئ src/", "status": "failed"}])
except AttributeError:
    pass
app.processEvents()
btn = [b for b in plan.findChildren(QPushButton) if b.text() == "حاول تاني بتوضيح"]
if not btn:
    fails.append("مفيش زرار «حاول تاني بتوضيح» على النقطة الفاشلة")
else:
    btn[0].click()
    app.processEvents()
    if seen != [3]:
        fails.append("الزرار مابلّغش النقطة 3: %r" % (seen,))

# 2) المسار الحقيقي: التوضيح بيتحط في الحمولة ويتبعت لـ/api/plan/retry
calls.clear()
zn.QInputDialog.getText = staticmethod(lambda *a, **k: ("المراجع رفض بسبب نص فاضي", True))
w = zn.MainWindow()
w.current_project = "path-109"
w.plan_retry(3)
retry = [c for c in calls if c["url"] == "/api/plan/retry"]
if not retry:
    fails.append("مفيش نداء /api/plan/retry، النداءات: %r" % (calls,))
else:
    p = retry[0]["payload"] or {}
    if p.get("note") != "المراجع رفض بسبب نص فاضي" or int(p.get("num") or 0) != 3 or p.get("project") != "path-109":
        fails.append("الحمولة غلط: %r" % (p,))

if fails:
    for f in fails:
        print("FAIL " + f)
    sys.exit(1)
print("PASS A109: الزرار بيبلّغ النقطة، والتوضيح بيوصل /api/plan/retry مع رقم النقطة والمشروع")
