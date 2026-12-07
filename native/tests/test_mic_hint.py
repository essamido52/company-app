"""المايك من غير مفتاح ومن غير موديل أوفلاين: سطر واحد واضح، والتنزيل يبدأ لوحده.

محمد طلب إن المايك يقول سطر واحد مفهوم (زي فقاعة R01) بدل رسالة خطأ تقنية، وإن
الموديل الأوفلاين ينزل لوحده أول مرة بتقدّم ظاهر من غير ما يوقف الواجهة.
"""
import importlib.util
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")

from PySide6.QtWidgets import QApplication

app = QApplication.instance() or QApplication(sys.argv[:1])
spec = importlib.util.spec_from_file_location("zaynox_native", SRC)
zn = importlib.util.module_from_spec(spec)
sys.modules["zaynox_native"] = zn
spec.loader.exec_module(zn)

fails = []
calls = []
state = {"support": {"micReady": False, "offline": {"binary": True, "model": False, "downloading": False}},
         "model": {"downloading": True, "percent": 42, "note": "بنزّل الموديل الأوفلاين: 42% (240 ميجا من 547 ميجا)"}}


def fake_api(path, payload=None, timeout=5, port=None):
    calls.append((path, payload is not None))
    if path == "/api/speech/support":
        return dict(state["support"])
    if path == "/api/speech/model":
        if payload is not None:
            state["support"] = {"micReady": False, "offline": {"binary": True, "model": False, "downloading": True}}
            return {"ok": True, "started": True}
        return dict(state["model"])
    return {}


zn.api = fake_api
zn.HAVE_AUDIO = True

w = zn.MainWindow()
w.resize(900, 620)
app.processEvents()
try:
    w.apply_theme("نهار Day")
except Exception:
    pass

# 1) دوس المايك من غير مفتاح ولا موديل
w.chat.mic_press()
app.processEvents()
hint = w.chat.rateMsg.text().strip()
if hint != zn.SPEECH_NO_KEY_HINT:
    fails.append("السطر اللي ظهر مش السطر المطلوب: %r" % hint)
if "Groq" not in hint or "موديل أوفلاين" not in hint:
    fails.append("السطر مش بيقول الحلّين: %r" % hint)

w.grab().save("/downloads/z88-mic-hint.png")

# 2) التنزيل بدأ لوحده
if ("/api/speech/model", True) not in calls:
    fails.append("التنزيل ما بدأش لوحده: %r" % (calls,))

# 3) التقدّم بيبان على الشاشة
w.chat._poll_model()
app.processEvents()
if "42%" not in w.chat.rateMsg.text() or "بينزل" not in w.chat.rateMsg.text():
    fails.append("التقدّم مش ظاهر: %r" % w.chat.rateMsg.text())

w.grab().save("/downloads/z88-mic-progress.png")

# 4) لما يخلص: يقول جاهز ويسكت المؤقت
state["model"] = {"ready": True, "downloading": False, "note": "الصوت الأوفلاين جاهز"}
w.chat._poll_model()
app.processEvents()
if w.chat.rateMsg.text().strip() != "":
    fails.append("سطر فضل موجود بعد ما بقى شغال: %r" % w.chat.rateMsg.text())

# 4ب) السطر بيتلف بدل ما يتقطع في نص الكلمة
if not w.chat.rateMsg.wordWrap():
    fails.append("سطر الحالة مش بيلف النص")

# 5) لو فيه مفتاح Groq: المايك ما بيقولش السطر ده
calls.clear()
state["support"] = {"micReady": True, "groqKey": True, "offline": {"binary": True, "model": False}}
w.chat.mic_press()
app.processEvents()
if w.chat.rateMsg.text().strip() == zn.SPEECH_NO_KEY_HINT:
    fails.append("قال السطر رغم إن فيه مفتاح Groq")

if fails:
    print("فشل:")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("ناجح: سطر واحد واضح من غير مفتاح، والتنزيل بيبدأ لوحده والتقدّم بيبان")
