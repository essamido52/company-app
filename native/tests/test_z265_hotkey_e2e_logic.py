"""z265: منطق إثبات الاختصار العام بيتفحص على أي نظام.

السكربت الحقيقي (tests/slow/test_hotkey_e2e.py) بيتشغّل في جوب ويندوز وبيرسل
Ctrl+Alt+J من بره. اللي هنا بيثبت نفس المنطق: quick_ask بيفتح الشات ويحط التركيز
وبيسجل إن المصدر «hotkey»، والتحقق بيرفض كل خطوة ناقصة ويقول أي خطوة.
"""
import importlib.util
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
NATIVE = os.path.dirname(HERE)
sys.path.insert(0, NATIVE)
import zaynox_native as zn
from PySide6.QtWidgets import QApplication

spec = importlib.util.spec_from_file_location(
    "hotkey_e2e", os.path.join(HERE, "slow", "test_hotkey_e2e.py"))
e2e = importlib.util.module_from_spec(spec)
spec.loader.exec_module(e2e)

fails = []


def check(cond, msg):
    if not cond:
        fails.append(msg)


class FakeState:
    def __init__(self, fg=7, page="chat", focus=True, log="quick ask from hotkey"):
        self.fg = fg
        self._page = page
        self._focus = focus
        self._log = log

    def foreground(self):
        return self.fg

    def page(self):
        return self._page

    def focus_ok(self):
        return self._focus

    def log_text(self):
        return self._log


def log_since(offset):
    """الجزء الجديد بس من اللوج: اللوج بيتراكم بين الرنّات، فالقراءة من الأول
    كانت بتخلي فحص «المصدر» يعدّي على سطر قديم من رنة سابقة."""
    try:
        with open(zn.LOGPATH, "r", encoding="utf-8", errors="replace") as f:
            f.seek(offset)
            return f.read()
    except OSError:
        return ""


def log_size():
    try:
        return os.path.getsize(zn.LOGPATH)
    except OSError:
        return 0


def run_verify(state, our=7):
    out = []
    rc = e2e.verify_effect(state, our, timeout=0.12, say=out.append)
    return rc, "\n".join(out)


class FakeSender:
    """بديل user32 لإرسال الأحداث: SendInput بيرجّع الأعداد اللي تتحدد،
    وkeybd_event بيتسجل عشان نتأكد إن المسار البديل بيشتغل."""

    def __init__(self, counts, keybd_raises=False):
        self.counts = list(counts)
        self.keybd = []
        self.keybd_raises = keybd_raises
        self.errors = 0

    def SendInput(self, n, arr, size):
        self.errors = 5  # ERROR_ACCESS_DENIED نموذج
        return self.counts.pop(0) if self.counts else 0

    def keybd_event(self, vk, scan, flags, extra):
        if self.keybd_raises:
            raise OSError("no desktop")
        self.keybd.append((vk, flags))

    def GetLastError(self):
        return self.errors


def main():
    app = QApplication.instance() or QApplication(sys.argv[:1])
    zn.set_boot_phase(False)
    w = zn.MainWindow()
    w.resize(900, 620)
    w.show()
    for _ in range(8):
        app.processEvents()

    # 1) النداء من الاختصار العام: الشات بيتفتح، التركيز على الصندوق، والمصدر مسجل
    mark = log_size()
    w.quick_ask("hotkey")
    for _ in range(10):
        app.processEvents()
    check(w.current_page == "chat", "quick_ask مافتحش الشات: %r" % (w.current_page,))
    box = getattr(w.chat, "input", None) or getattr(w.chat, "inp", None)
    fw = QApplication.focusWidget()
    check(box is not None and fw is not None and (fw is box or box.isAncestorOf(fw)),
          "صندوق الكتابة ماخدش التركيز: %r" % (fw,))
    log = log_since(mark)
    check("quick ask from hotkey" in log, "اللوج مافيهوش مصدر الاختصار: %r" % log[-200:])

    # 2) والنداء الداخلي بيتسجل بمصدره
    mark2 = log_size()
    w.quick_ask()
    log2 = log_since(mark2)
    check("quick ask from ui" in log2, "النداء الداخلي اتسجل بمصدر غلط: %r" % log2[-200:])

    # 2ب) إرسال الأحداث: عدّاد + إعادة محاولة + مسار بديل
    seq = e2e.ctrl_alt_j_sequence()
    out = []
    u = FakeSender([3, 6])
    ok = e2e.press_keys(u, seq, "Ctrl+Alt+J", say=out.append)
    check(ok is True, "المحاولة التانية اللي رجعت 6/6 ماتقبلتش")
    check(not u.keybd, "المسار البديل اشتغل من غير داعي")
    check(any("رجّع 3 من 6" in l for l in out), "عدد الأحداث مش مطبوع: %r" % out)

    u2 = FakeSender([0, 0, 0])
    out2 = []
    ok2 = e2e.press_keys(u2, seq, "Ctrl+Alt+J", say=out2.append)
    check(ok2 is True, "المسار البديل keybd_event ماشتغلش لما SendInput رجّع صفر")
    check(len(u2.keybd) == len(seq), "keybd_event مابعتش كل الأحداث: %r" % (u2.keybd,))

    u3 = FakeSender([0, 0, 0], keybd_raises=True)
    out3 = []
    ok3 = e2e.press_keys(u3, seq, "Ctrl+Alt+J", say=out3.append)
    check(ok3 is False, "الإرسال ادّعى نجاح والاتنين فشلوا")

    check(e2e.ENV_CANNOT_INJECT == 3, "كود «البيئة مابتسمحش بالحقن» اتغير: %r" % e2e.ENV_CANNOT_INJECT)

    # 3) التحقق: كل حاجة تمام
    rc, out = run_verify(FakeState())
    check(rc == 0, "الحالة السليمة اترفضت: %r" % out)
    check("PASS" in out, "مفيش PASS في الحالة السليمة")

    # 4) النافذة مارجعتش المقدمة
    rc, out = run_verify(FakeState(fg=99))
    check(rc == 1 and "4أ" in out, "المقدمة الغلط مامسكتتش: %r" % out)

    # 5) الشات مافتحش
    rc, out = run_verify(FakeState(page="home"))
    check(rc == 1 and "4ب" in out, "الشات مامسكتش: %r" % out)

    # 6) التركيز ماجاش
    rc, out = run_verify(FakeState(focus=False))
    check(rc == 1 and "4ج" in out, "التركيز مامسكتش: %r" % out)

    # 7) اللوج مافيهوش إن المصدر الاختصار
    rc, out = run_verify(FakeState(log="quick ask from ui"))
    check(rc == 1 and "4د" in out, "مصدر النداء مامسكش: %r" % out)

    w.close()
    if fails:
        print("FAIL")
        for f in fails:
            print(" -", f)
        return 1
    print("OK: quick_ask بيفتح الشات ويسجل المصدر، والتحقق بيرفض كل خطوة ناقصة باسمها")
    return 0


sys.exit(main())
