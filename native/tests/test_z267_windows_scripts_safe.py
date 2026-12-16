"""z267: سكربتات ويندوز مايقعش منها سطر طباعة، ومفيش GetLastError على user32.

على CI السكربت وقع بـAttributeError: function 'GetLastError' not found جوه سطر
طباعة، فمارجعش لا بنجاح ولا بفشل ولا بحالة «البيئة مابتسمحش بالحقن». الاختبار ده
بيمنع رجوع الغلط ده: مفيش user32.GetLastError في السكربتات، وكود الخطأ بيتقري من
مكانه الصح، والطباعة اللي بترمي مابتفسدش الحكم.
"""
import importlib.util
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
SLOW = os.path.join(HERE, "slow")

fails = []


def check(cond, msg):
    if not cond:
        fails.append(msg)


def load(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


class FakeSender:
    def __init__(self, counts, keybd_raises=False):
        self.counts = list(counts)
        self.keybd = []
        self.keybd_raises = keybd_raises

    def SendInput(self, n, arr, size):
        return self.counts.pop(0) if self.counts else 0

    def keybd_event(self, vk, scan, flags, extra):
        if self.keybd_raises:
            raise OSError("no desktop")
        self.keybd.append((vk, flags))


def boom(_msg):
    raise RuntimeError("الطباعة وقعت")


def main():
    e2e = load("hk_e2e", os.path.join(SLOW, "test_hotkey_e2e.py"))
    reg = load("hk_reg", os.path.join(SLOW, "test_hotkey_register.py"))

    # 1) مفيش نداء GetLastError على user32 في أي سكربت (ولا سطر في الشرح)
    for name, path in (("test_hotkey_e2e.py", os.path.join(SLOW, "test_hotkey_e2e.py")),
                       ("test_hotkey_register.py", os.path.join(SLOW, "test_hotkey_register.py"))):
        src = open(path, encoding="utf-8").read()
        # الشرح مسموح بيقول الغلط، النداء نفسه ممنوع
        code = "\n".join(l for l in src.splitlines() if not l.strip().startswith("#"))
        check("user32.GetLastError(" not in code, "%s: لسه فيه نداء user32.GetLastError" % name)
        check("last_error()" in code, "%s: مفيش helper لقراءة كود الخطأ" % name)

    # 2) helper كود الخطأ بيرجّع رقم على أي نظام، ومابيرميش
    for name, mod in (("e2e", e2e), ("register", reg)):
        try:
            v = mod.last_error()
        except Exception as e:
            check(False, "%s: last_error رمت %r" % (name, e))
            continue
        check(isinstance(v, int), "%s: last_error رجّعت %r مش رقم" % (name, v))

    # 3) طباعة بترمي مابتفسدش الحكم: الإرسال بيكمل وبيرجّع صح
    ok = e2e.press_keys(FakeSender([6]), e2e.ctrl_alt_j_sequence(), "Ctrl+Alt+J", say=boom)
    check(ok is True, "press_keys وقعت/فشلت لما الطباعة رمت")
    ok2 = e2e.press_keys(FakeSender([0, 0, 0]), e2e.ctrl_alt_j_sequence(), "Ctrl+Alt+J", say=boom)
    check(ok2 is True, "المسار البديل ماشتغلش لما الطباعة رمت")
    ok3 = e2e.press_keys(FakeSender([0, 0, 0], keybd_raises=True), e2e.ctrl_alt_j_sequence(),
                         "Ctrl+Alt+J", say=boom)
    check(ok3 is False, "الإرسال ادّعى نجاح والاتنين فشلوا (مع طباعة رامية)")

    # 4) نفس الحكاية في سكربت التسجيل: say بترمي والحكم يفضل صح
    class U:
        def __init__(self):
            self.registered = {}

        def RegisterHotKey(self, hwnd, hid, mods, vk):
            self.registered[hid] = (mods, vk)
            return 1

        def UnregisterHotKey(self, hwnd, hid):
            self.registered.pop(hid, None)
            return 1

    class HK:
        available = False
        note = ""

        def start(self):
            self.available = True
            self.note = "شغال من أي برنامج: Ctrl+Alt+J"

        def stop(self):
            self.available = False

    rc = reg.run_checks(U(), HK, say=boom, timeout=0.1)
    check(rc == 0, "run_checks فشلت لما الطباعة رمت: %r" % rc)

    if fails:
        print("FAIL")
        for f in fails:
            print(" -", f)
        return 1
    print("OK: مفيش user32.GetLastError، كود الخطأ من مكانه الصح، والطباعة مابتفسدش الحكم")
    return 0


sys.exit(main())
