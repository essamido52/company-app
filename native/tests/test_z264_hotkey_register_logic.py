"""z264: منطق فحص الاختصار العام بيتفحص بمزيف على أي نظام.

السكربت الحقيقي (tests/slow/test_hotkey_register.py) بيتشغّل في جوب ويندوز،
واللي هنا بيثبت نفس المنطق من غير ويندوز: تركيبة محجوزة = فشل واضح بيقول جرّب
إيه، والكلاس لازم يسجّل ويشيل. ده بيمنع إن السكربت يعدّي وهو مش بيفحص حاجة.
"""
import importlib.util
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
NATIVE = os.path.dirname(HERE)
SLOW = os.path.join(HERE, "slow", "test_hotkey_register.py")

spec = importlib.util.spec_from_file_location("hotkey_register", SLOW)
hr = importlib.util.module_from_spec(spec)
spec.loader.exec_module(hr)

fails = []


def check(cond, msg):
    if not cond:
        fails.append(msg)


class FakeUser32:
    """بديل user32: بيحاكي اختصارات محجوزة ومسجّلة."""

    def __init__(self, taken=()):
        self.taken = set(taken)          # تركيبات محجوزة لبرامج تانية
        self.registered = {}             # id -> (mods, vk)
        self.errors = 0
        self.calls = []

    def RegisterHotKey(self, hwnd, hid, mods, vk):
        self.calls.append(("reg", hid, mods, vk))
        if (mods, vk) in self.taken:
            self.errors = 1409
            return 0
        if hid in self.registered:
            self.errors = 1409
            return 0
        self.registered[hid] = (mods, vk)
        return 1

    def UnregisterHotKey(self, hwnd, hid):
        self.calls.append(("unreg", hid))
        if hid in self.registered:
            del self.registered[hid]
            return 1
        self.errors = 1419
        return 0

    def GetLastError(self):
        return self.errors


class FakeHotkey:
    def __init__(self, ok=True):
        self.ok = ok
        self.available = False
        self.note = "لسه ما اتسجّلش"
        self.started = 0
        self.stopped = 0

    def start(self):
        self.started += 1
        if self.ok:
            self.available = True
            self.note = "شغال من أي برنامج: Ctrl+Alt+J"
        else:
            self.note = "Ctrl+Alt+J محجوز لبرنامج تاني على الجهاز"

    def stop(self):
        self.stopped += 1
        self.available = False


def main():
    out = []

    # 1) كل حاجة متاحة: بيعدّي، وبيسجّل ويشيل فعلاً
    u = FakeUser32()
    hk = FakeHotkey()
    rc = hr.run_checks(u, lambda: hk, say=out.append, timeout=0.2)
    check(rc == 0, "الحالة السليمة رجعت %r: %r" % (rc, out[-3:]))
    check(hk.started == 1 and hk.stopped == 1, "الكلاس ماتشغّلش/ماتوقفش صح")
    check(any(c[0] == "unreg" for c in u.calls), "مفيش أي إزالة اتعملت")
    check(not u.registered, "اختصارات فضلت مسجّلة: %r" % (u.registered,))

    # 2) Ctrl+Alt+J محجوز: فشل، والرسالة بتقول جرّب إيه
    u2 = FakeUser32(taken={(hr.COMBOS[0][1], hr.COMBOS[0][2])})
    out2 = []
    rc2 = hr.run_checks(u2, lambda: FakeHotkey(), say=out2.append, timeout=0.2)
    text = "\n".join(out2)
    check(rc2 == 1, "تركيبة محجوزة عدّت كأنها نجحت (%r)" % rc2)
    check("FAIL" in text and "Ctrl+Alt+J" in text, "سبب الفشل مش واضح: %r" % text)
    check("جرّبنا" in text, "السكربت مابيقولش جرّب إيه: %r" % text)
    check("Ctrl+Alt+Shift+J=متاح" in text or "Ctrl+Alt+K=متاح" in text,
          "البدائل المتاحة مش مذكورة: %r" % text)

    # 3) الكلاس ماسجّلش: فشل وبيقول السبب
    u3 = FakeUser32()
    out3 = []
    rc3 = hr.run_checks(u3, lambda: FakeHotkey(ok=False), say=out3.append, timeout=0.1)
    check(rc3 == 1, "كلاس ماسجّلش عدّى كأنه نجح")
    check(any("GlobalHotkey" in l for l in out3), "الفشل مابيقولش مين: %r" % out3)

    # 4) الكلاس سجّل وماشالش: فشل
    class Stuck(FakeHotkey):
        def stop(self):
            self.stopped += 1  # بيسيب available=True

    out4 = []
    rc4 = hr.run_checks(FakeUser32(), lambda: Stuck(), say=out4.append, timeout=0.1)
    check(rc4 == 1, "اختصار فضل مسجّل بعد stop عدّى كأنه نجح")

    if fails:
        print("FAIL")
        for f in fails:
            print(" -", f)
        return 1
    print("OK: منطق فحص الاختصار العام صح (متاح/محجوز/الكلاس ماسجّلش/ماشالش)")
    return 0


sys.exit(main())
