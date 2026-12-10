"""تكافؤ النافذة مع الويب — 141 (فرّع)، 144 (اسمع)، 152 (حاول تاني بتوضيح).

كل بند بيتأكد إن الزرار موجود على الرسالة/الصف الصح، وإن اللي بيتبعت للسيرفر
نفس أسماء الحقول اللي الويب بيستخدمها، وإن رسالة الفشل جاية من السيرفر.
"""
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
replies = {}


def fake_api(path, payload=None, *a, **k):
    calls.append((path, payload))
    key = path.split("?")[0]
    if callable(replies.get(key)):
        return replies[key](payload)
    return replies.get(key)


zn.api = fake_api
zn.LAST_ERROR = {"status": 0, "text": ""}

msgs = [{"id": 11, "who": "user", "text": "عايز شاشة دخول", "ts": "2026-12-10T13:00:00+02:00"},
        {"id": 12, "who": "company", "text": "تمام، هنعملها", "ts": "2026-12-10T13:01:00+02:00"}]
w = zn.MainWindow()
w.resize(1044, 720)
w.show()
w.apply_theme("نهار Day")
for _ in range(6):
    app.processEvents()
w.chat.render(msgs, True)
for _ in range(4):
    app.processEvents()
labels = [b.text() for b in w.chat.findChildren(QPushButton)]
if labels.count("اسمع") != 1:
    fails.append("144: لازم «اسمع» على رد الشركة بس (%d)" % labels.count("اسمع"))
if labels.count("فرّع") != 2:
    fails.append("141: لازم «فرّع» على كل رسالة (%d)" % labels.count("فرّع"))

# --- 141: التفريع بيبعت رقم الرسالة نفسه -----------------------------------
w.current_project = "chatproj"
zn.ask_text = lambda *a, **k: ("chatproj-branch", True)   # project name comes from ask_text
replies["/api/chat/branch"] = {"ok": "اتفرعت المحادثة باسم chatproj-branch"}
_branch_btns = [b for b in w.chat.findChildren(QPushButton) if b.text() == "فرّع"]
if len(_branch_btns) < 2:
    fails.append("141: زرار «فرّع» مش على الرسايل")
else:
    _branch_btns[1].click()
br = [c for c in calls if c[0] == "/api/chat/branch"]
if not br:
    fails.append("141: التفريع مابعتش للسيرفر")
else:
    body = br[-1][1] or {}
    if body.get("up_to") != 12 or body.get("from") != "chatproj" or body.get("to") != "chatproj-branch":
        fails.append("141: جسم التفريع غلط (%r)" % (body,))
if "اتفرعت" not in w.chat.errLine.text():
    fails.append("141: نتيجة التفريع مش معروضة")
# رسالة من غير رقم: مفيش تخمين
w.chat_branch(None)
if "مش معاها رقم" not in w.chat.errLine.text():
    fails.append("141: رسالة من غير id المفروض تتقال صريح")

# --- 152: إعادة نقطة فاشلة بتوضيح -----------------------------------------
w.current_project = "chatproj"
w.plan.render([{"num": 7, "text": "ربط الدفع", "status": "failed"}], {})
for _ in range(4):
    app.processEvents()
pb = [b.text() for b in w.plan.findChildren(QPushButton)]
if "حاول تاني بتوضيح" not in pb:
    fails.append("152: زرار الإعادة مش على الصف الفاشل")
zn.QInputDialog.getText = staticmethod(lambda *a, **k: ("المفتاح كان ناقص", True))
replies["/api/plan/retry"] = {"ok": "النقطة رجعت مستنية بالتوضيح"}
_retry_btns = [b for b in w.plan.findChildren(QPushButton) if b.text() == "حاول تاني بتوضيح"]
if not _retry_btns:
    fails.append("152: زرار الإعادة مش موجود على الصف")
else:
    _retry_btns[0].click()
rt = [c for c in calls if c[0] == "/api/plan/retry"]
if not rt:
    fails.append("152: الإعادة مابعتتش")
else:
    body = rt[-1][1] or {}
    if body.get("num") != 7 or body.get("project") != "chatproj" or not body.get("note"):
        fails.append("152: جسم الإعادة غلط (%r)" % (body,))
if "رجعت مستنية" not in w.plan.msg.text():
    fails.append("152: نتيجة الإعادة مش معروضة")

# --- 144: القراءة بصوت: بيسأل /api/tts وبيقول الحقيقة لما مفيش صوت --------
src = open(os.path.join(HERE, "zaynox_native.py"), encoding="utf-8").read()
if "/api/tts" not in src:
    fails.append("144: مفيش نداء لـ/api/tts")
if "QMediaPlayer" not in src:
    fails.append("144: مفيش مشغل صوت (QtMultimedia)")
replies["/api/tts"] = {"available": False, "note": "مفيش صوت على الجهاز ده"}
w.chat.render(msgs, True)
for _ in range(4):
    app.processEvents()
_speak_btns = [b for b in w.chat.findChildren(QPushButton) if b.text() == "اسمع"]
if not _speak_btns:
    fails.append("144: زرار «اسمع» مش موجود على رد الشركة")
else:
    _speak_btns[0].click()
    for _ in range(4):
        app.processEvents()
    # الضغط بيوصل لمسار الصوت فعلًا: هنا مفيش باك-إند، فاللي لازم يظهر هو
    # الرد الصادق اللي بيقول إن الصوت ماجاش، مش زرار ساكت
    line = w.chat.errLine.text()
    if "صوت" not in line:
        fails.append("144: دوس «اسمع» ماعملش حاجة معروضة (%r)" % line)

w.close()
if fails:
    print("FAIL")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("PASS")
