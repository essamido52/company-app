"""تكافؤ النافذة مع الويب — الدفعة الأولى: 81، 194، 198، 185، 179/180، 195، 105، 191.

كل بند هنا بيتأكد من حاجة واحدة بس: إن الواجهة بتقرا وبتكتب نفس المسار اللي
الويب بيستخدمه، وإن اللي بيتعرض على الشاشة جاي من رد السيرفر مش من تخمين.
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

# --- fake transport: كل نداء بيتسجل، والرد من الجدول اللي بنحدده -----------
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

# --- 81: وضع الوصول ---------------------------------------------------------
replies["/api/access"] = {
    "mode": "custom",
    "mode_label": "مخصص",
    "roots": ["/tmp/proj"],
    "custom_paths": ["/tmp/proj"],
    "modes": [{"id": "projects", "label": "فولدرات المشاريع بس"},
              {"id": "machine", "label": "الجهاز كله"},
              {"id": "custom", "label": "مخصص"}],
    "always_closed": "ملفات المفاتيح مقفولة",
}
sett = zn.SettingsPage()
sett.render_access(zn.api("/api/access"))
if "مخصص" not in sett.accMode.text():
    fails.append("81: نص الوضع الحالي مش جاي من السيرفر")
if "/tmp/proj" not in sett.accRoots.text():
    fails.append("81: المسموح مش معروض")
if set(sett.accBtns) != {"projects", "machine", "custom"}:
    fails.append("81: أزرار الأوضاع ناقصة")

# --- 194: مقاس النافذة ------------------------------------------------------
replies["/api/uiprefs"] = {"window": {"w": 1000, "h": 640, "x": 40, "y": 60}}
w = zn.MainWindow()
w.resize(1044, 720)
w.show()
w.apply_theme("نهار Day")
for _ in range(6):
    app.processEvents()
w._restore_geom()
_sw = app.primaryScreen().availableGeometry().width()
_want_w = min(1000, _sw)  # الكود بيحصر المقاس في الشاشة، والشاشة هنا 800
if (w.width(), w.height()) != (_want_w, 640):
    fails.append("194: المقاس المحفوظ ماترجعش (%sx%s بدل %sx640)" % (w.width(), w.height(), _want_w))
w._save_geom()
saved = [p for p in calls if p[0] == "/api/uiprefs" and isinstance(p[1], dict)]
if not saved or "win_w" not in (saved[-1][1] or {}):
    fails.append("194: المقاس ماتحفظش على السيرفر")

# --- 198: آخر مشروع ---------------------------------------------------------
w._remember_project("proj-a")
if ("/api/lastproject", {"project": "proj-a"}) not in calls:
    fails.append("198: آخر مشروع ماتسجلش")

# --- 185: فلتر المزودين -----------------------------------------------------
provs = [{"id": "p%d" % i, "name": "مزود %d" % i} for i in range(11)]
provs[0]["name"] = "OpenRouter"
provs[1]["name"] = "OpenAI-compatible"
replies["/api/accounts/meta"] = {"meta": {}, "colors": {"أزرق": "#60a5fa"}}
replies["/api/usage/history"] = {"days": [], "hint": "مفيش"}
mp = zn.ModelsPage()
mp.render({"providers": provs, "accounts": [], "_meta": {}, "_meta_colors": {}}, {}, [])
mp._searchBox.setText("open")
if "2" not in mp._searchCount.text():
    fails.append("185: عدّاد الفلتر غلط (%r)" % mp._searchCount.text())
mp._searchBox.setText("")
if mp._searchCount.text() != "":
    fails.append("185: العدّاد فضل ظاهر بعد مسح البحث")

# --- 179/180: لون ووسوم وملاحظة --------------------------------------------
replies["/api/accounts/meta/set"] = {"ok": True}
mp._save_meta("acc1", "عميل, تجربة", "#60a5fa", "ملاحظة")
sent = [p for p in calls if p[0] == "/api/accounts/meta/set"]
if not sent:
    fails.append("179: الحفظ مابعتش للسيرفر")
else:
    body = sent[-1][1] or {}
    if body.get("tags") != ["عميل", "تجربة"] or body.get("color") != "#60a5fa":
        fails.append("179: جسم الحفظ غلط (%r)" % (body,))

# --- 195: تشغيل/تعطيل جماعي -------------------------------------------------
mp.render({"providers": provs, "accounts": [
    {"ID": "acc1", "Label": "حساب 1", "Provider": "p0", "Enabled": True},
    {"ID": "acc2", "Label": "حساب 2", "Provider": "p0", "Enabled": True},
], "_meta": {}, "_meta_colors": {}}, {}, [])
if len(getattr(mp, "_accChecks", {})) != 2:
    fails.append("195: صناديق الاختيار مش على كل حساب")
mp._bulk(True)
if "اختار" not in (mp._bulkCnt.text() if hasattr(mp, "_bulkCnt") else ""):
    fails.append("195: مفيش رسالة لما مفيش حساب متحدد")
for _c in mp._accChecks.values():
    _c.setChecked(True)
mp._bulk(False)
bulk = [p for p in calls if p[0] == "/api/accounts/toggle-bulk"]
if not bulk:
    fails.append("195: الطلب الجماعي مابعتش")
else:
    body = bulk[-1][1] or {}
    if sorted(body.get("ids") or []) != ["acc1", "acc2"] or body.get("enabled") is not False:
        fails.append("195: جسم الطلب الجماعي غلط (%r)" % (body,))

# --- 105: شكل المفتاح -------------------------------------------------------
replies["/api/account/guess-provider"] = {"ok": True, "guess": True, "provider": "openrouter", "name": "OpenRouter"}
mp._guessLast = ""
mp._guess_provider("sk-or-v1-abcdefgh1234")
if "OpenRouter" not in mp.guessLbl.text() or "تخمين" not in mp.guessLbl.text():
    fails.append("105: تخمين شكل المفتاح مش معروض (%r)" % mp.guessLbl.text())
replies["/api/account/guess-provider"] = {"ok": True, "guess": False}
mp._guessLast = ""
mp._guess_provider("zzz-unknown-key-1234")
if "مش بيقول" not in mp.guessLbl.text():
    fails.append("105: حالة «مش معروف» مش واضحة")

# --- 191: سجل الاستخدام -----------------------------------------------------
mp.render({"providers": provs, "accounts": [], "_meta": {}, "_meta_colors": {},
           "_usage_hist": {"days": [{"date": "2026-12-10", "requests": 4, "failures": 1, "avg_ms": 110}],
                           "total_requests": 4, "weeks": [{"week": "2026-W50", "requests": 4, "days": 1}]}},
          {}, [])
_dates = [lb.text().strip() for lb in mp.findChildren(zn.QLabel)]
if "2026-12-10" not in _dates:
    fails.append("191: صف اليوم مش معروض في السجل")
if not any("4 طلب" in t for t in _dates):
    fails.append("191: أرقام اليوم مش معروضة")

w.close()
if fails:
    print("FAIL")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("PASS")
