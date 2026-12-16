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
