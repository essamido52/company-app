"""149 (شغل وقت الفراغ) — قسم في «التشغيل» ومفتاح في الإعدادات.

المطلوب: مقفول افتراضيًا، اقتراح + فرق + موافقة لكل دفعة، وتراجع عن التطبيق.
"""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, HERE)

import zaynox_native as zn  # noqa: E402
from PySide6.QtWidgets import QApplication, QCheckBox, QLabel, QPushButton  # noqa: E402

app = QApplication.instance() or QApplication(sys.argv[:1])
fails = []
calls = []
replies = {}
zn.LAST_ERROR = {"status": 0, "text": ""}

state = {
    "cfg": {"ok": True, "budget_left": 2,
            "config": {"enabled": False, "projects": ["proj-a"], "idle_minutes": 15, "daily_budget": 2}},
    "batches": [],
}


def cfg_ep(payload=None):
    if payload is None:
        return state["cfg"]
    if state.get("cfg_fail"):
        return {"ok": False}
    cf = dict(state["cfg"]["config"])
    for k in ("enabled", "projects", "idle_minutes", "daily_budget"):
        if k in payload:
            cf[k] = payload[k]
    state["cfg"] = {"ok": True, "budget_left": 2, "config": cf}
    return state["cfg"]


def batches_ep(payload=None):
    return {"ok": True, "batches": state["batches"]}


def fake_api(path, payload=None, *a, **k):
    calls.append((path, payload))
    key = path.split("?")[0]
    v = replies.get(key)
    if callable(v):
        return v(payload)
    return v


zn.api = fake_api
replies["/api/idle/config"] = cfg_ep
replies["/api/idle/batches"] = batches_ep

w = zn.MainWindow()
w.resize(1044, 720)
w.show()
w.apply_theme("نهار Day")
for _ in range(6):
    app.processEvents()
ops = w.ops
sett = w.sett


def buttons():
    app.processEvents()
    return [b for b in ops.idleCard.findChildren(QPushButton)]


def btn(text):
    for b in buttons():
        if b.text() == text:
            return b
    return None


def picks():
    app.processEvents()
    return [c for c in ops.idleCard.findChildren(QCheckBox) if c is not ops.idleOn]


def texts(widget):
    return [l.text() for l in widget.findChildren(QLabel)]


def sent(path):
    return [c for c in calls if c[0] == path and isinstance(c[1], dict)]


# --- القسم موجود في «التشغيل» ------------------------------------------------
if "وقت الفراغ" not in texts(ops.idleCard):
    fails.append("149: كارت «وقت الفراغ» مش في صفحة التشغيل")
if ops.listLay.indexOf(ops.idleCard) < 0:
    fails.append("149: الكارت مش متحطوط في قايمة صفحة التشغيل")
if ops.idleCard.isHidden():
    fails.append("149: الكارت مخفي")

# --- مقفول افتراضيًا ---------------------------------------------------------
ops.render_idle(state["cfg"], {"batches": []}, force=True)
sett.render_idle_switch(False)
if ops.idleOn.isChecked():
    fails.append("149: القسم طالع مفعّل والسيرفر بيقول مقفول")
if sett.idleSetChk.isChecked():
    fails.append("149: مفتاح الإعدادات طالع مفعّل والسيرفر بيقول مقفول")

# --- الإعدادات معروضة من السيرفر ---------------------------------------------
if ops.idleProjects.text() != "proj-a":
    fails.append("149: المشاريع المسموحة مش من السيرفر (%r)" % ops.idleProjects.text())
if ops.idleMin.value() != 15 or ops.idleBud.value() != 2:
    fails.append("149: الدقايق/الميزانية مش من السيرفر (%r/%r)" % (ops.idleMin.value(), ops.idleBud.value()))
if "2" not in ops.idleLeft.text():
    fails.append("149: المتبقي من ميزانية اليوم مش معروض (%r)" % ops.idleLeft.text())
if not any("مفيش دفعات" in t for t in texts(ops.idleCard)):
    fails.append("149: مفيش كلام بيقول إنه لسه مفيش دفعات")

# ومفيش كلمة «مقفول» في أي سطر ثابت والبرنامج شغّال: الحالة بس هي اللي بتقولها
state["cfg"]["config"]["enabled"] = True
ops.render_idle(state["cfg"], {"batches": []}, force=True)
sett.render_idle_switch(True)
if not ops.idleOn.isChecked() or not sett.idleSetChk.isChecked():
    fails.append("149: المفتاح مش متعرض شغّال والسيرفر بيقول شغّال")
for t in texts(ops.idleCard) + [sett.idleSetNote.text()]:
    if "مقفول" in t:
        fails.append("149: كلمة «مقفول» ظاهرة والبرنامج شغّال (%r)" % t)
if "مقفول" in sett.idleSetChk.text() or "مفعّل" in sett.idleSetChk.text():
    fails.append("149: عنوان المفتاح نفسه بيقول حالة (%r)" % sett.idleSetChk.text())
if "شغّال" not in sett.idleSetNote.text():
    fails.append("149: سطر الحالة مش بيقول شغّال (%r)" % sett.idleSetNote.text())
sett.render_idle_switch(False)
if "مقفول" not in sett.idleSetNote.text():
    fails.append("149: سطر الحالة مش بيقول مقفول (%r)" % sett.idleSetNote.text())
if "مقفول" in sett.idleSetChk.text():
    fails.append("149: عنوان المفتاح فيه «مقفول» (%r)" % sett.idleSetChk.text())
state["cfg"]["config"]["enabled"] = False
ops.render_idle(state["cfg"], {"batches": []}, force=True)

# --- دفعة مستنية: اختيار لكل ملف + الفرق + الموافقة على المحدد ----------------
state["batches"] = [{
    "id": "b1", "project": "proj-a", "created": "2026-12-10 13:00", "status": "pending",
    "report": "لقيت دالتين مكررتين", "changes": [
        {"path": "src/a.py", "added": 4, "removed": 1, "reason": "دالة مكررة", "diff": "-x\n+y"},
        {"path": "src/b.py", "added": 2, "removed": 2, "reason": "اسم غلط", "diff": "-z\n+w"},
    ]}]
ops.render_idle(state["cfg"], batches_ep(), force=True)
pk = picks()
if len(pk) != 2:
    fails.append("149: عدد اختيارات الملفات في الدفعة مش 2 (%d)" % len(pk))
if not all(c.isChecked() for c in pk):
    fails.append("149: الملفات جاية من غير علامة، والمفروض كلها متعلمة في الأول")
if not any("دالة مكررة" in t for t in texts(ops.idleCard)):
    fails.append("149: سبب التغيير مش معروض")
diffs = [d.toPlainText() for d in ops.idleCard.findChildren(zn.QTextEdit)]
if not any("+y" in d for d in diffs):
    fails.append("149: الفرق (diff) مش معروض")

# المستخدم شال علامة ملف: الموافقة لازم تبعته لوحده
pk[1].setChecked(False)
app.processEvents()
okb = btn("وافق على المحدد")
if okb is None:
    fails.append("149: زرار «وافق على المحدد» مش موجود")
else:
    replies["/api/idle/approve"] = {"ok": True, "batch": {"id": "b1", "status": "applied", "applied": ["src/a.py"]}}
    okb.click()
    app.processEvents()
    ap = sent("/api/idle/approve")
    if not ap or ap[-1][1].get("id") != "b1" or ap[-1][1].get("paths") != ["src/a.py"]:
        fails.append("149: الموافقة مابعتتش الملفات المحددة بس (%r)" % (ap[-1][1] if ap else None))

# --- التحديث الدوري مابيضيّعش اختيار المستخدم ---------------------------------
state["batches"][0]["changes"].append(
    {"path": "src/c.py", "added": 1, "removed": 0, "reason": "سطر زيادة", "diff": "+q"})
ops.render_idle(state["cfg"], batches_ep(), force=True)
pk2 = picks()
if len(pk2) != 3:
    fails.append("149: الدفعة ماتحدّثتش بعد ما اتغيّرت (%d)" % len(pk2))
still = {c.text(): c.isChecked() for c in pk2}
if still.get("src/b.py"):
    fails.append("149: إعادة الرسم رجّعت علامة ملف المستخدم شالها")
if not still.get("src/a.py") or not still.get("src/c.py"):
    fails.append("149: ملفات تانية فقدت علامتها مع إعادة الرسم")

# --- الرفض: بالمعرّف بس ------------------------------------------------------
state["batches"] = [{"id": "b2", "project": "proj-a", "created": "2026-12-10 13:10", "status": "pending",
                     "report": "اقتراح", "changes": [{"path": "src/d.py", "added": 1, "removed": 1,
                                                      "reason": "تبسيط", "diff": "-a\n+b"}]}]
ops.render_idle(state["cfg"], batches_ep(), force=True)
rb = btn("ارفض الدفعة")
if rb is None:
    fails.append("149: زرار «ارفض الدفعة» مش موجود")
else:
    replies["/api/idle/reject"] = {"ok": True}
    rb.click()
    app.processEvents()
    rj = sent("/api/idle/reject")
    if not rj or rj[-1][1].get("id") != "b2":
        fails.append("149: الرفض مابعتش معرّف الدفعة")
    if "paths" in (rj[-1][1] if rj else {}):
        fails.append("149: الرفض بعت مسارات، والمفروض يرفض الدفعة كلها")

# --- التراجع عن التطبيق ------------------------------------------------------
state["batches"] = [{"id": "b3", "project": "proj-a", "created": "2026-12-10 13:20", "status": "applied",
                     "report": "اتطبّق", "applied": ["src/a.py"], "changes": []}]
ops.render_idle(state["cfg"], batches_ep(), force=True)
if not any("اتطبّق على الملفات دي" in t for t in texts(ops.idleCard)):
    fails.append("149: الدفعة المطبّقة مش بتقول اترمي على إيه")
if "src/a.py" not in " ".join(texts(ops.idleCard)):
    fails.append("149: الدفعة المطبّقة مش بتقول الملف اللي اتغيّر")
ub = btn("ارجع عنها")
if ub is None:
    fails.append("149: زرار «ارجع عنها» مش موجود للدفعة المطبّقة")
else:
    replies["/api/idle/undo"] = {"ok": True}
    ub.click()
    app.processEvents()
    ud = sent("/api/idle/undo")
    if not ud or ud[-1][1].get("id") != "b3":
        fails.append("149: التراجع مابعتش معرّف الدفعة")

# --- الحفظ: القيم اللي المستخدم كتبها هي اللي بتتبعت --------------------------
ops.idleOn.setChecked(True)
ops.idleProjects.setText("proj-a, proj-b")
ops.idleMin.setValue(30)
ops.idleBud.setValue(3)
sb = btn("احفظ")
if sb is None:
    fails.append("149: زرار الحفظ مش موجود")
else:
    sb.click()
    app.processEvents()
    sv = sent("/api/idle/config")
    if not sv:
        fails.append("149: الحفظ مابعتش الإعدادات")
    else:
        got = sv[-1][1]
        if got.get("enabled") is not True or got.get("projects") != ["proj-a", "proj-b"] \
                or got.get("idle_minutes") != 30 or got.get("daily_budget") != 3:
            fails.append("149: الإعدادات اتبعتت غلط (%r)" % got)
    if not ops.idleOn.isChecked() or ops.idleMin.value() != 30:
        fails.append("149: بعد الحفظ الخانات مش على اللي السيرفر رجّعه")

# --- حفظ مرفوض: الخانات ترجع للمحفوظ والرسالة من السيرفر ----------------------
state["cfg_fail"] = True
zn.LAST_ERROR = {"status": 400, "text": "اسم مشروع غير سليم: proj-x"}
ops.idleProjects.setText("proj-x")
sb = btn("احفظ")
if sb is not None:
    sb.click()
    app.processEvents()
if "مقدرتش أحفظ" not in ops.idleMsg.text() or "proj-x" not in ops.idleMsg.text():
    fails.append("149: رسالة فشل الحفظ مش من السيرفر (%r)" % ops.idleMsg.text())
if ops.idleProjects.text() != "proj-a, proj-b":
    fails.append("149: الخانة فضلت على قيمة مرفوضة (%r)" % ops.idleProjects.text())
state["cfg_fail"] = False
zn.LAST_ERROR = {"status": 0, "text": ""}

# --- الاقتراح: محتاج مشروع ---------------------------------------------------
w.current_project = None
pb = btn("اقترح دلوقتي للمشروع الحالي")
if pb is None:
    fails.append("149: زرار الاقتراح مش موجود")
else:
    pb.click()
    app.processEvents()
    if "اختار مشروع" not in ops.idleMsg.text():
        fails.append("149: الاقتراح من غير مشروع ماقالش للمستخدم يختار (%r)" % ops.idleMsg.text())
    w.current_project = "proj-a"
    replies["/api/idle/propose"] = {"ok": True, "batch": {"id": "b4", "status": "pending", "changes": []}}
    pb = btn("اقترح دلوقتي للمشروع الحالي")
    pb.click()
    app.processEvents()
    pr = sent("/api/idle/propose")
    if not pr or pr[-1][1].get("project") != "proj-a":
        fails.append("149: الاقتراح مابعتش المشروع الحالي (%r)" % (pr[-1][1] if pr else None))

# --- مفتاح الإعدادات بيحافظ على المشاريع المحفوظة ----------------------------
calls[:] = []
sett.idleSetChk.setChecked(False)
app.processEvents()
calls[:] = []
sett.idleSetChk.setChecked(True)
app.processEvents()
sw = sent("/api/idle/config")
if not sw:
    fails.append("149: مفتاح الإعدادات مابعتش حاجة")
elif sw[-1][1].get("enabled") is not True or sw[-1][1].get("projects") != ["proj-a", "proj-b"]:
    fails.append("149: مفتاح الإعدادات مسح المشاريع المحفوظة (%r)" % sw[-1][1])

# --- أي رسالة للمستخدم ممنوع فيها مسار endpoint أو رقم HTTP -------------------
bad = [ops.idleMsg.text(), ops.idleLeft.text(), sett.idleSetNote.text()] + texts(ops.idleCard)
for t in bad:
    if "/api/" in t or "HTTP" in t or " 40" in t or " 50" in t:
        fails.append("149: نص للمستخدم فيه مسار endpoint أو رقم HTTP (%r)" % t)

print("FAILS: %d" % len(fails))
for f in fails:
    print(" - " + f)
sys.exit(1 if fails else 0)
