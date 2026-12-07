"""كل نداء بيخزن خطأه هو: خطأ ميزة قديمة مايظهرش في ميزة تانية،
ومفيش مسار endpoint ولا رقم HTTP في أي نص للمستخدم."""
import importlib.util
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")

spec = importlib.util.spec_from_file_location("zaynox_native", SRC)
zn = importlib.util.module_from_spec(spec)
sys.modules["zaynox_native"] = zn
spec.loader.exec_module(zn)

fails = []

# خطأ قديم من صفحة تانية، زي اللي ظهر في الشات
zn.LAST_ERROR = {"status": 404, "path": "/api/selfcheck", "text": "مفيش تقرير لسه",
                 "body": "", "network": False}

# نداء جديد بيفشل (مفيش سيرفر على البورت ده)
r = zn.api("/api/chat/send", {"Project": "p", "Text": "t"}, timeout=3, port=1)
if r is not None:
    fails.append("النداء رجع نتيجة رغم إن مفيش سيرفر")
if zn.LAST_ERROR.get("path") != "/api/chat/send":
    fails.append("LAST_ERROR لسه شايل مسار قديم: %r" % zn.LAST_ERROR.get("path"))
if zn.LAST_ERROR.get("status") == 404:
    fails.append("LAST_ERROR لسه شايل رقم قديم")

txt = zn.api_fail_text("/api/chat/send", status=zn.LAST_ERROR.get("status"),
                       server_text=zn.LAST_ERROR.get("text"), next_step="ابعت الرسالة تاني.")
if "/api/" in txt or "selfcheck" in txt:
    fails.append("النص فيه مسار endpoint: %r" % txt)
if "404" in txt or "(4" in txt or "(5" in txt:
    fails.append("النص فيه رقم HTTP: %r" % txt)
if "ابعت الرسالة تاني" not in txt:
    fails.append("الخطوة الجاية مش بتاعة النداء: %r" % txt)

# نص الخطأ الافتراضي كمان مافيهوش مسار ولا رقم
plain = zn.api_fail_text("/api/chat/send", status=500, server_text="مشكلة")
if "/api/" in plain or "500" in plain:
    fails.append("النص الافتراضي فيه مسار أو رقم: %r" % plain)

# كل نص خطأ في البرنامج: مفيش مسار endpoint ظاهر للمستخدم
if zn.api_action("/api/some-unknown-thing") != "الطلب":
    fails.append("اسم النداء المجهول بيرجع مسار: %r" % zn.api_action("/api/some-unknown-thing"))

if fails:
    print("FAIL")
    for f in fails:
        print("  -", f)
    sys.exit(1)
print("ok: خطأ كل نداء لوحده، ومفيش مسار ولا رقم HTTP في نص المستخدم")
