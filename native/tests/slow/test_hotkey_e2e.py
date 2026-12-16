"""الاختصار العام Ctrl+Alt+J — إثبات سلوكي كامل على ويندوز.

بيتشغّل في جوب ويندوز لوحده:
    python3 native/tests/slow/test_hotkey_e2e.py

اللي بيثبته (مش بس إن RegisterHotKey رجع نجاح):
1) البرنامج نفسه شغال بنافذة حقيقية (MainWindow بتاع zaynox_native).
2) نافذة بريئة (notepad) في المقدمة.
3) Ctrl+Alt+J بيتبعت من بره بـSendInput.
4) نافذة البرنامج بترجع المقدمة (GetForegroundWindow == مقبضها)، والبرنامج بيفتح
   صفحة الشات، وصندوق الكتابة بياخد التركيز، واللوج بيقول إن النداء جه من
   الاختصار العام (hotkey).
5) أي خطوة ماحصلتش = فشل، والرسالة بتقول أي خطوة بالظبط.

لو ZAYNOX_BACKEND متحدد بمكان محرك البرنامج، بيتشغّل مع النافذة (نفس اللي بيحصل
عند المستخدم). من غير محرك، سلوك الاختصار نفسه هو اللي بيتفحص، والسكربت بيقول كده.
"""
import ctypes
import os
import subprocess
import sys
import time
from ctypes import wintypes

HERE = os.path.dirname(os.path.abspath(__file__))
NATIVE = os.path.dirname(os.path.dirname(HERE))

SW_RESTORE = 9
INPUT_KEYBOARD = 1
KEYEVENTF_KEYUP = 0x0002
VK_CONTROL = 0x11
VK_MENU = 0x12
VK_J = 0x4A


class KEYBDINPUT(ctypes.Structure):
    _fields_ = [("wVk", wintypes.WORD), ("wScan", wintypes.WORD), ("dwFlags", wintypes.DWORD),
                ("time", wintypes.DWORD), ("dwExtraInfo", ctypes.POINTER(ctypes.c_ulong))]


class INPUT(ctypes.Structure):
    class _U(ctypes.Union):
        _fields_ = [("ki", KEYBDINPUT)]

    _anonymous_ = ("u",)
    _fields_ = [("type", wintypes.DWORD), ("u", _U)]


def _key(vk, up=False):
    inp = INPUT()
    inp.type = INPUT_KEYBOARD
    inp.ki.wVk = vk
    inp.ki.wScan = 0
    inp.ki.dwFlags = KEYEVENTF_KEYUP if up else 0
    inp.ki.time = 0
    inp.ki.dwExtraInfo = None
    return inp


def send_ctrl_alt_j(user32):
    """Ctrl+Alt+J حقيقي من بره البرنامج. بترجّع True لو SendInput قبل كل الأحداث."""
    seq = [_key(VK_CONTROL), _key(VK_MENU), _key(VK_J),
           _key(VK_J, True), _key(VK_MENU, True), _key(VK_CONTROL, True)]
    arr = (INPUT * len(seq))(*seq)
    sent = int(user32.SendInput(len(seq), arr, ctypes.sizeof(INPUT)))
    return sent == len(seq)


def force_foreground(user32, hwnd):
    """بتجيب النافذة للمقدمة وبتتأكد. ويندوز بيمنع سرقة المقدمة، فبنلف حولها
    بـAttachThreadInput لو الطريقة المباشرة ماشتغلتش."""
    user32.ShowWindow(hwnd, SW_RESTORE)
    user32.SetForegroundWindow(hwnd)
    if int(user32.GetForegroundWindow()) == int(hwnd):
        return True
    fg = int(user32.GetForegroundWindow())
    tid_fg = user32.GetWindowThreadProcessId(fg, None) if fg else 0
    tid_me = int(user32.GetCurrentThreadId())
    attached = False
    if tid_fg and tid_fg != tid_me:
        attached = bool(user32.AttachThreadInput(tid_me, tid_fg, True))
    try:
        user32.BringWindowToTop(hwnd)
        user32.SetForegroundWindow(hwnd)
        user32.SetFocus(hwnd)
    finally:
        if attached:
            user32.AttachThreadInput(tid_me, tid_fg, False)
    return int(user32.GetForegroundWindow()) == int(hwnd)


def find_window_for_pid(user32, pid):
    """أول نافذة ظاهرة بعنوان للعملية دي."""
    found = []

    @ctypes.WINFUNCTYPE(wintypes.BOOL, wintypes.HWND, wintypes.LPARAM)
    def cb(hwnd, _lp):
        if not user32.IsWindowVisible(hwnd):
            return True
        owner = wintypes.DWORD()
        user32.GetWindowThreadProcessId(hwnd, ctypes.byref(owner))
        if int(owner.value) != int(pid):
            return True
        n = int(user32.GetWindowTextLengthW(hwnd))
        if n <= 0:
            return True
        buf = ctypes.create_unicode_buffer(n + 1)
        user32.GetWindowTextW(hwnd, buf, n + 1)
        if buf.value.strip():
            found.append((int(hwnd), buf.value))
            return False
        return True

    user32.EnumWindows(cb, 0)
    return found[0] if found else (0, "")


def wait_until(cond, timeout, pump=None, clock=time.time):
    deadline = clock() + timeout
    while clock() < deadline:
        if cond():
            return True
        if pump is not None:
            pump()
        time.sleep(0.05)
    return cond()


def verify_effect(state, our_hwnd, timeout=5.0, pump=None, clock=time.time, say=print):
    """بيتحقق من نتيجة الاختصار بالترتيب، وبيقول أي خطوة فشلت.

    state: أي كائن فيه foreground() وpage() وfocus_ok() وlog_text().
    """
    ok = wait_until(lambda: int(state.foreground()) == int(our_hwnd), timeout, pump=pump, clock=clock)
    if not ok:
        say("FAIL 4أ: نافذة البرنامج مارجعتش المقدمة بعد Ctrl+Alt+J "
            "(المقدمة دلوقتي: %r، المتوقع: %r)" % (state.foreground(), our_hwnd))
        return 1
    say("   4أ: نافذة البرنامج بقت في المقدمة")

    ok = wait_until(lambda: state.page() == "chat", timeout, pump=pump, clock=clock)
    if not ok:
        say("FAIL 4ب: البرنامج مافتحش صفحة الشات (الصفحة الحالية: %r)" % (state.page(),))
        return 1
    say("   4ب: صفحة الشات اتفتحت")

    ok = wait_until(lambda: bool(state.focus_ok()), timeout, pump=pump, clock=clock)
    if not ok:
        say("FAIL 4ج: صندوق الكتابة ماخدش التركيز")
        return 1
    say("   4ج: صندوق الكتابة واخد التركيز")

    ok = wait_until(lambda: "quick ask from hotkey" in (state.log_text() or ""), timeout, pump=pump, clock=clock)
    if not ok:
        say("FAIL 4د: اللوج مافيهوش إن النداء جه من الاختصار العام (hotkey)")
        return 1
    say("   4د: اللوج بيقول إن النداء جه من الاختصار العام")
    say("PASS hotkey-e2e: الاختصار فتح البرنامج وفتح الشات وحط التركيز، ومصدره مسجل")
    return 0


class LiveState:
    """حالة البرنامج الحقيقية: مقدمة ويندوز + صفحة + تركيز + لوج."""

    def __init__(self, user32, win, zn):
        self.user32 = user32
        self.win = win
        self.zn = zn

    def foreground(self):
        return int(self.user32.GetForegroundWindow())

    def page(self):
        return getattr(self.win, "current_page", "")

    def focus_ok(self):
        from PySide6.QtWidgets import QApplication

        box = getattr(self.win.chat, "input", None) or getattr(self.win.chat, "inp", None)
        fw = QApplication.focusWidget()
        if box is None or fw is None:
            return False
        return fw is box or box.isAncestorOf(fw)

    def log_text(self):
        try:
            with open(self.zn.LOGPATH, "r", encoding="utf-8", errors="replace") as f:
                return f.read()[-20000:]
        except OSError:
            return ""


def main():
    if not sys.platform.startswith("win"):
        print("hotkey-e2e: SendInput/GetForegroundWindow ويندوز بس — مابيتنفذش هنا.")
        print("SKIP (الحكم الحقيقي في جوب ويندوز)")
        return 0

    user32 = ctypes.windll.user32
    os.environ["QT_QPA_PLATFORM"] = "windows"
    sys.path.insert(0, NATIVE)
    import zaynox_native as zn
    from PySide6.QtWidgets import QApplication

    app = QApplication.instance() or QApplication(sys.argv[:1])
    pump = app.processEvents

    print("1) تشغيل البرنامج:")
    w = zn.MainWindow()
    w.resize(1044, 740)
    w.showNormal()
    w.raise_()
    w.activateWindow()
    for _ in range(20):
        pump()
        time.sleep(0.03)
    our_hwnd = int(w.winId())
    bp = os.environ.get("ZAYNOX_BACKEND", "").strip()
    if bp and os.path.exists(bp):
        try:
            res = zn.backend_start_sync(bp, zn.PORT)
            print("   المحرك:", "شغال" if (res or {}).get("ok") else ("مش شغال: %r" % (res,)))
        except Exception as e:
            print("   المحرك ماشتغلش (مش شرط للاختصار): %r" % (e,))
    else:
        print("   من غير محرك (ZAYNOX_BACKEND مش متحدد) — الاختصار نفسه هو اللي بيتفحص")
    print("   نافذة البرنامج: hwnd=%d" % our_hwnd)

    print("2) نافذة بريئة في المقدمة (notepad):")
    note = subprocess.Popen(["notepad.exe"])
    note_hwnd = 0
    deadline = time.time() + 10
    while time.time() < deadline and not note_hwnd:
        pump()
        note_hwnd, title = find_window_for_pid(user32, note.pid)
        time.sleep(0.1)
    if not note_hwnd:
        print("FAIL 2: نافذة notepad ماظهرتش (pid=%s)" % note.pid)
        note.terminate()
        w.close()
        return 1
    if not force_foreground(user32, note_hwnd):
        print("FAIL 2: notepad ماجاش المقدمة (المقدمة: %r)" % int(user32.GetForegroundWindow()))
        note.terminate()
        w.close()
        return 1
    print("   notepad في المقدمة: hwnd=%d عنوان=%r" % (note_hwnd, title))

    print("3) بعت Ctrl+Alt+J من بره بـSendInput:")
    if not send_ctrl_alt_j(user32):
        print("FAIL 3: SendInput مابعتش كل الأحداث")
        note.terminate()
        w.close()
        return 1
    print("   الأحداث اتبعتت")

    rc = verify_effect(LiveState(user32, w, zn), our_hwnd, timeout=8.0, pump=pump)

    try:
        note.terminate()
    except Exception:
        pass
    w.close()
    return rc


if __name__ == "__main__":
    sys.exit(main())
