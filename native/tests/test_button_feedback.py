"""الزرار لازم يبان أثره على الشاشة فورًا: «فعّل»/«وقّف» في أدوات المشروع، و«اضغط القديم دلوقتي».

اللي حصل: «فعّل» كانت بتكتب النتيجة في skLbl، وrefresh_skills بتكتب فوقه ملخص المكتبة،
فالدوسة كانت بتمسح نتيجتها بنفسها. والاتنين كانوا بينادوا المحرك على خيط الواجهة،
فالمستخدم بيدوس ومفيش أي حاجة بتحصل لثواني.

الاختبار بيقيس الزمن من الدوس لحد أول أثر ظاهر، وبيتأكد إن الشغل التقيل مابيقفلش الواجهة.
"""
import importlib.util
import os
import re
import sys
import time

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
LIB = {"items": [{"name": "a", "collection": "alpha", "enabled": True}], "count": 1, "enabled": 1,
       "collections": {"alpha": 1}}


def router(table):
    def fake(path, *a, **k):
        for key, val in table.items():
            if path.startswith(key):
                return val() if callable(val) else val
        return None
    return fake


def settle(pred, seconds=6.0):
    """بيدوّر الحدث ويعالج أحداث الواجهة لحد ما الشرط يتحقق (الشغل بقى على خيط تاني)."""
    end = time.time() + seconds
    while time.time() < end:
        app.processEvents()
        if pred():
            return True
        time.sleep(0.01)
    return False


w = zn.MainWindow()
real_refresh = w.refresh
w.refresh = lambda *a, **k: real_refresh(True)  # نفس دورة إعادة الرسم، بس متزامنة
w._fetch = lambda proj: {"v": None, "projects": []}
# صفحة واحدة كاملة الأول: الأدوات بتتبنى جوه render، والزرار مش موجود قبلها
w.refresh()

# ------------------------------------------------ 1) «فعّل» في أدوات المشروع
zn.api = router({"/api/skills/library": LIB,
                 "/api/skills/injected": {"items": []},
                 "/api/skills/toggle": {"ok": "تم", "changed": 2, "enabled": True}})
t0 = time.perf_counter()
w.skills_toggle("alpha", True)
first = time.perf_counter() - t0
if first > 1.0:
    fails.append("أول أثر من «فعّل» خد %.3f ثانية" % first)
if "بفعّل مهارات alpha" not in w.ops.skMsg.text():
    fails.append("مفيش سطر «بفعّل…» فورًا: %r" % w.ops.skMsg.text())
if w.ops.skOnBtn.isEnabled():
    fails.append("زرار «فعّل» فضل شغال وهو بينفّذ")
if not settle(lambda: "اتفعّلت 2 مهارة في alpha" in w.ops.skMsg.text()):
    fails.append("نتيجة التفعيل مش ظاهرة جنب الزرار: %r" % w.ops.skMsg.text())
if not w.ops.skOnBtn.isEnabled():
    fails.append("زرار «فعّل» فضل مقفول بعد ما خلص")
if w.ops._skMsg != w.ops.skMsg.text():
    fails.append("الرسالة مش محفوظة لإعادة الرسم: %r" % w.ops._skMsg)
if "مكتبة المهارات" not in w.ops.skLbl.text():
    fails.append("سطر المكتبة اتكتب فوقه نتيجة الزرار: %r" % w.ops.skLbl.text())

# وقّف على نفس المجموعة: كلام مختلف، عشان الدوسة التانية تبان
zn.api = router({"/api/skills/library": LIB,
                 "/api/skills/injected": {"items": []},
                 "/api/skills/toggle": {"ok": "تم", "changed": 1, "enabled": False}})
w.skills_toggle("alpha", False)
if not settle(lambda: "اتوقفت 1 مهارة في alpha" in w.ops.skMsg.text()):
    fails.append("نتيجة الإيقاف مش ظاهرة: %r" % w.ops.skMsg.text())

# فشل حقيقي: الرسالة تقول فشل
zn.api = router({"/api/skills/library": LIB, "/api/skills/injected": {"items": []},
                 "/api/skills/toggle": {"error": "مفيش مهارة بالاسم ده"}})
w.skills_toggle("alpha", True)
if not settle(lambda: "التفعيل فشل" in w.ops.skMsg.text()):
    fails.append("فشل التفعيل مش ظاهر: %r" % w.ops.skMsg.text())

# ---------------------------------------- 2) «اضغط القديم دلوقتي» في التخزين
PACK_SKIP = {"packed_files": 3, "original_bytes": 40 << 20, "packed_bytes": 4 << 20,
             "skipped_files": 2, "skipped_bytes": 620 << 20, "max_file_bytes": 200 << 20,
             "errors": []}
zn.api = router({"/api/store/pack": PACK_SKIP, "/api/store/stats": {}, "/api/store/list": []})
t0 = time.perf_counter()
w.store_pack()
first = time.perf_counter() - t0
if first > 1.0:
    fails.append("أول أثر من «اضغط القديم» خد %.3f ثانية" % first)
if "بضغط الملفات القديمة" not in w.res.msg.text():
    fails.append("مفيش سطر «بضغط…» فورًا: %r" % w.res.msg.text())
if w.res.packBtn.isEnabled():
    fails.append("زرار الضغط فضل شغال وهو بينفّذ")
if not settle(lambda: "اتضغط 3 ملف" in w.res.msg.text()):
    fails.append("نتيجة الضغط مش ظاهرة: %r" % w.res.msg.text())
txt = w.res.msg.text()
if "اتخطى 2 ملف" not in txt:
    fails.append("الملفات اللي اتخطت مش ظاهرة: %r" % txt)
if "200" not in txt:
    fails.append("حد حجم الملف مش ظاهر في الرسالة: %r" % txt)
if not re.search(r"\d\d:\d\d:\d\d", txt):
    fails.append("مفيش وقت للمحاولة، فالدوسة التانية هتبان زي الأولى: %r" % txt)
if w.res._stickyMsg != txt:
    fails.append("رسالة الضغط مش محفوظة لإعادة الرسم: %r" % w.res._stickyMsg)
if not w.res.packBtn.isEnabled():
    fails.append("زرار الضغط فضل مقفول بعد ما خلص")

# ملف فشل: الرسالة تقول كام ملف فشل وأول سبب
PACK_ERR = {"packed_files": 0, "original_bytes": 0, "packed_bytes": 0, "skipped_files": 0,
            "skipped_bytes": 0, "max_file_bytes": 200 << 20, "errors": ["a.log: التحقق من الضغط فشل"]}
zn.api = router({"/api/store/pack": PACK_ERR, "/api/store/stats": {}, "/api/store/list": []})
w.store_pack()
if not settle(lambda: "فشل 1 ملف" in w.res.msg.text()):
    fails.append("الملف اللي فشل مش ظاهر: %r" % w.res.msg.text())

# مفيش حاجة تستاهل: الرسالة تقولها بالعربي مش «اتضغط 0 ملف»
PACK_NONE = {"packed_files": 0, "original_bytes": 0, "packed_bytes": 0, "skipped_files": 0,
             "skipped_bytes": 0, "max_file_bytes": 200 << 20, "errors": []}
zn.api = router({"/api/store/pack": PACK_NONE, "/api/store/stats": {}, "/api/store/list": []})
w.store_pack()
if not settle(lambda: "اتضغط 0 ملف — مفيش ملفات أقدم من ساعة" in w.res.msg.text()):
    fails.append("حالة «مفيش حاجة تستاهل» مش واضحة: %r" % w.res.msg.text())
# الشكل واحد في الحالتين: السطر بيبدأ بـ«اتضغط» والعدد موجود، عشان القارئ يعرف اتعمل إيه
if not w.res.msg.text().startswith("اتضغط 0 ملف"):
    fails.append("سطر حالة الصفر مش بنفس شكل سطر الشغل: %r" % w.res.msg.text())

# ------------------- 3) الشغل التقيل مابيقفلش الواجهة: المحرك بطيء 1.5 ثانية والزرار بيرجع فورًا
def slow_pack(path, *a, **k):
    if path.startswith("/api/store/pack"):
        time.sleep(1.5)
        return PACK_SKIP
    return router({"/api/store/stats": {}, "/api/store/list": []})(path, *a, **k)


zn.api = slow_pack
t0 = time.perf_counter()
w.store_pack()
first = time.perf_counter() - t0
if first > 0.5:
    fails.append("الواجهة اتقفلت %.3f ثانية في نداء بطيء" % first)
mid = settle(lambda: False, seconds=0.4)  # 0.4 ثانية والواجهة بتعالج أحداث
if mid:
    fails.append("settle المفروض يرجع False لو الشرط ماتحققش")
if not settle(lambda: "اتضغط 3 ملف" in w.res.msg.text(), seconds=6.0):
    fails.append("النتيجة مارجعتش بعد نداء بطيء: %r" % w.res.msg.text())

if fails:
    for f in fails:
        print("FAIL:", f)
    raise SystemExit(1)
print("ok: أول أثر في أقل من ثانية، النتيجة بتوصل بعدين، والواجهة مابتعلّقش")
