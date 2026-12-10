"""تكافؤ النافذة مع الويب — الدفعة التانية: 158، 181، 156، 160، 167.

كل بند بيتأكد إن الزرار على الرئيسية بينادي نفس مسار الويب بنفس الأسماء،
وإن اللي بيتعرض على الشاشة جاي من رد السيرفر.
"""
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
replies = {}


def fake_api(path, payload=None, *a, **k):
    calls.append((path, payload))
    key = path.split("?")[0]
    if callable(replies.get(key)):
        return replies[key](payload)
    return replies.get(key)


zn.api = fake_api
zn.LAST_ERROR = {"status": 0, "text": ""}

replies["/api/status"] = {"projects": [{"name": "p-one", "total": 0, "accepted": 0},
                                       {"name": "p-two", "total": 0, "accepted": 0}]}
replies["/api/d/productivity"] = {"total_requests": 3, "note": "من اللوج",
                                  "days": [{"day": "2026-12-10", "requests": 3, "ok": 2, "failed": 1, "avg_ms": 120, "busiest_hour": "10:00"}]}

w = zn.MainWindow()
w.resize(1044, 720)
w.show()
w.apply_theme("نهار Day")
for _ in range(6):
    app.processEvents()

# --- 158: استيراد فولدر -----------------------------------------------------
seq = [("/tmp/src", True)]
_names = [("imp-one", True), ("copy-one", True)]
zn.QInputDialog.getText = staticmethod(lambda *a, **k: seq.pop(0))
zn.ask_text = lambda *a, **k: _names.pop(0)   # project-name fields come from ask_text
replies["/api/projects/import-folder"] = {"ok": "استوردنا 3 ملف للمشروع imp-one", "files": 3, "skipped": 1}
w.home.impBtn.click()
imp = [c for c in calls if c[0] == "/api/projects/import-folder"]
if not imp:
    fails.append("158: الاستيراد مابعتش للسيرفر")
else:
    body = imp[-1][1] or {}
    if body.get("project") != "imp-one" or body.get("path") != "/tmp/src":
        fails.append("158: جسم الاستيراد غلط (%r)" % (body,))
if "استوردنا" not in w.home.msg.text():
    fails.append("158: نتيجة الاستيراد مش معروضة")

# --- 181: نسخ مشروع ---------------------------------------------------------
replies["/api/project/clone"] = {"ok": True, "from": "p-one", "to": "copy-one"}
w.home.render([{"name": "p-one", "total": 0, "accepted": 0},
               {"name": "p-two", "total": 0, "accepted": 0}], True, "1.0")
for _ in range(4):
    app.processEvents()
_clone_btns = [b for b in w.home.findChildren(zn.QPushButton) if b.text() == "انسخ"]
if not _clone_btns:
    fails.append("181: زرار «انسخ» مش على كارت المشروع")
else:
    _clone_btns[0].click()
cl = [c for c in calls if c[0] == "/api/project/clone"]
if not cl or (cl[-1][1] or {}).get("from") != "p-one" or (cl[-1][1] or {}).get("to") != "copy-one":
    fails.append("181: النسخ مابعتش بالأسماء الصح (%r)" % (cl[-1][1] if cl else None,))

# --- 156: مقارنة مشروعين ----------------------------------------------------
zn.QInputDialog.getItem = staticmethod(lambda *a, **k: ("p-one", True))
replies["/api/runs/compare"] = {"ok": True, "diff": {"a": {"label": "p-one", "accepted": 2, "total": 3, "events": 5, "failures": 0},
                                                     "b": {"label": "p-two", "accepted": 1, "total": 3, "events": 4, "failures": 1},
                                                     "accepted_delta": 1, "event_delta": 1, "better": "p-one", "summary": "p-one أحسن"}}
shown = {}
zn.QMessageBox.information = staticmethod(lambda parent, title, text, *a, **k: shown.update(text=text))
w._projects_cache = [{"name": "p-one"}, {"name": "p-two"}]
w.home.cmpBtn.click()
cmp_calls = [c for c in calls if c[0] == "/api/runs/compare"]
if not cmp_calls:
    fails.append("156: المقارنة مابعتتش")
if "p-one أحسن" not in (shown.get("text") or ""):
    fails.append("156: ملخص المقارنة مش معروض (%r)" % (shown.get("text") or "")[:60])

# --- 160: مولّد الأفكار -----------------------------------------------------
replies["/api/ideas/generate"] = {"ok": True, "ideas": ["فكرة واحدة", "فكرة تانية"], "note": "مكالمة واحدة"}
if "أفكار" not in w.home.ideaBtn.text():
    fails.append("160: زرار الأفكار مش موجود على الرئيسية")
zn.QMessageBox.information = staticmethod(lambda *a, **k: None)
zn.QDialog.exec = lambda self: (self.show(), app.processEvents(), 0)[-1]
w.home.ideaBtn.click()
for _ in range(4):
    app.processEvents()
_dlg = [d for d in w.findChildren(zn.QDialog)][-1]
_topic = _dlg.findChild(zn.QLineEdit)
_go = [b for b in _dlg.findChildren(zn.QPushButton) if b.text() == "اقترح أفكار"]
if _topic is None or not _go:
    fails.append("160: مودال الأفكار مفيش فيه خانة موضوع وزرار اقتراح")
else:
    _topic.setText("أدوات للمحاسبين")
    _go[0].click()
    for _ in range(4):
        app.processEvents()
    if not [c for c in calls if c[0] == "/api/ideas/generate"]:
        fails.append("160: دوس «اقترح أفكار» جوه المودال مابعتش للسيرفر")

# --- 167: لوحة الإنتاجية ----------------------------------------------------
_src = open(os.path.join(HERE, "zaynox_native.py"), encoding="utf-8").read()
if 'api("/api/d/productivity?days=14")' not in _src:
    fails.append("167: لوحة الإنتاجية مش مربوطة بـ/api/d/productivity")
w.home.render_productivity(zn.api("/api/d/productivity?days=14"))
for _ in range(4):
    app.processEvents()
if "3 طلب" not in w.home.prodSub.text():
    fails.append("167: أرقام الإنتاجية مش معروضة (%r)" % w.home.prodSub.text())

w.close()
if fails:
    print("FAIL")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("PASS")
