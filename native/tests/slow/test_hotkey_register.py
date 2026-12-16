"""الاختصار العام Ctrl+Alt+J — تسجيل حقيقي على ويندوز.

بيتشغّل في جوب ويندوز لوحده (مش جزء من السويت السريع):
    python3 native/tests/slow/test_hotkey_register.py

بيثبت تلات حاجات على جهاز ويندوز حقيقي:
1) Ctrl+Alt+J فعلاً متاح على الجهاز: RegisterHotKey رجع نجاح. لو محجوز لبرنامج
   تاني، السكربت بيجرّب تركيبات بديلة وبيقوم الجوب **فاشل** وهو بيقول جرّب إيه
   ونتيجة كل واحدة — مش بيتخطى.
2) بعد UnregisterHotKey الاختصار بيتحرر فعلاً (تسجيل تاني لنفس التركيبة بينجح).
3) كلاس البرنامج نفسه (GlobalHotkey) بيسجّل الاختصار الحقيقي وبيشيله عند stop()،
   وبيسيب الاختصار حر بعد كده.

المنطق كله في run_checks(user32, hotkey_factory): بيتحقن فيه الـuser32 والكلاس،
فنفس المنطق بيتفحص بمزيف على أي نظام (tests/test_z264_hotkey_register_logic.py)،
وبيتشغّل حقيقي على ويندوز من هنا. على غير ويندوز مفيش RegisterHotKey، فالسكربت
بيقول كده وبيخرج 0؛ الحكم الحقيقي هو جوب ويندوز.
"""
import ctypes
import os
import sys
import time

HERE = os.path.dirname(os.path.abspath(__file__))
NATIVE = os.path.dirname(os.path.dirname(HERE))

MOD_ALT = 0x0001
MOD_CONTROL = 0x0002
MOD_SHIFT = 0x0004
MOD_NOREPEAT = 0x4000

# (الاسم، المفاتيح، كود المفتاح) — الأول هو اختصار البرنامج الحقيقي
COMBOS = [
    ("Ctrl+Alt+J", MOD_CONTROL | MOD_ALT | MOD_NOREPEAT, 0x4A),
    ("Ctrl+Alt+Shift+J", MOD_CONTROL | MOD_ALT | MOD_SHIFT | MOD_NOREPEAT, 0x4A),
    ("Ctrl+Alt+K", MOD_CONTROL | MOD_ALT | MOD_NOREPEAT, 0x4B),
    ("Ctrl+Alt+Shift+K", MOD_CONTROL | MOD_ALT | MOD_SHIFT | MOD_NOREPEAT, 0x4B),
    ("Ctrl+Alt+F9", MOD_CONTROL | MOD_ALT | MOD_NOREPEAT, 0x78),
]


def last_error():
    """كود آخر خطأ من ويندوز.

    GetLastError في kernel32 مش user32. النداء الغلط (user32.GetLastError) كان
    بيرمي AttributeError جوه سطر طباعة، فالسكربت يقع قبل ما يطبع أي حكم — وده اللي
    حصل على CI. أي فشل هنا بيرجّع 0 بدل ما يوقف الفحص.
    """
    getters = []
    fn = getattr(ctypes, "get_last_error", None)
    if fn is not None:
        getters.append(fn)
    getters.append(lambda: ctypes.windll.kernel32.GetLastError())
    for g in getters:
        try:
            return int(g())
        except Exception:
            continue
    return 0


def say_safe(say, msg):
    """الطباعة تشخيص مش حكم: لو الطباعة نفسها وقعت، الحكم يكمل."""
    try:
        say(msg)
    except Exception:
        pass


def probe_combos(user32, say=print):
    """بيسجّل كل تركيبة ويشيلها على طول، ويرجّع النتيجة لكل واحدة."""
    rows = []
    for i, (name, mods, vk) in enumerate(COMBOS):
        hid = 0x2000 + i
        ok = bool(user32.RegisterHotKey(None, hid, mods, vk))
        err = 0 if ok else last_error()
        if ok:
            user32.UnregisterHotKey(None, hid)
        rows.append((name, ok, err))
        say_safe(say, "  %-18s %s%s" % (name, "متاح" if ok else "محجوز",
                                        "" if ok else " (خطأ %d)" % err))
    return rows


def run_checks(user32, hotkey_factory, pump=None, say=print, timeout=5.0):
    """كل الفحوصات. بترجّع 0 لو كله تمام، و1 لو حاجة فشلت (وبتقول السبب)."""
    say_safe(say, "1) فحص التركيبات على الجهاز:")
    rows = probe_combos(user32, say=say)
    main_name, main_mods, main_vk = COMBOS[0]
    if not rows[0][1]:
        say_safe(say, "FAIL: %s محجوز على الجهاز ده، ومش هنقدر نثبت الاختصار الحقيقي." % main_name)
        say_safe(say, "جرّبنا: %s" % ", ".join("%s=%s" % (r[0], "متاح" if r[1] else "محجوز") for r in rows))
        free = [r[0] for r in rows if r[1]]
        say_safe(say, "التركيبات المتاحة كانت: %s" % (", ".join(free) if free else "مفيش ولا واحدة"))
        say_safe(say, "الحل: تشيل اللي واخد %s من الـrunner، أو نغيّر اختصار البرنامج بموافقة مو." % main_name)
        return 1

    say_safe(say, "2) التسجيل والتحرير بنفس التركيبة:")
    hid = 0x2100
    if not user32.RegisterHotKey(None, hid, main_mods, main_vk):
        say_safe(say, "FAIL: تسجيل %s فشل (خطأ %d)" % (main_name, last_error()))
        return 1
    if not user32.UnregisterHotKey(None, hid):
        say_safe(say, "FAIL: UnregisterHotKey فشل (خطأ %d)" % last_error())
        return 1
    if not user32.RegisterHotKey(None, hid + 1, main_mods, main_vk):
        say_safe(say, "FAIL: الاختصار ماتحررش بعد الإزالة (خطأ %d)" % last_error())
        return 1
    user32.UnregisterHotKey(None, hid + 1)
    say_safe(say, "   التسجيل نجح، والإزالة حرّرت الاختصار فعلاً.")

    say_safe(say, "3) كلاس البرنامج نفسه (GlobalHotkey):")
    hk = hotkey_factory()
    hk.start()
    deadline = time.time() + timeout
    while time.time() < deadline and not hk.available:
        if pump is not None:
            pump()
        time.sleep(0.05)
    if not hk.available:
        say_safe(say, "FAIL: GlobalHotkey ماسجّلش الاختصار: %s" % hk.note)
        hk.stop()
        return 1
    if "Ctrl+Alt+J" not in hk.note:
        say_safe(say, "FAIL: الحالة مابتقولش الاختصار الصح: %s" % hk.note)
        hk.stop()
        return 1
    say_safe(say, "   اتسجل: %s" % hk.note)
    hk.stop()
    deadline = time.time() + timeout
    while time.time() < deadline and hk.available:
        if pump is not None:
            pump()
        time.sleep(0.05)
    if hk.available:
        say_safe(say, "FAIL: الاختصار فضل مسجّل بعد stop()")
        return 1
    if not user32.RegisterHotKey(None, 0x2200, main_mods, main_vk):
        say_safe(say, "FAIL: البرنامج ماحرّرش الاختصار بعد stop() (خطأ %d)" % last_error())
        return 1
    user32.UnregisterHotKey(None, 0x2200)

    say_safe(say, "PASS hotkey-register: %s متاح، التسجيل والتحرير شغالين، والبرنامج بيسجّل ويشيل." % main_name)
    return 0


def main():
    if not sys.platform.startswith("win"):
        print("hotkey-register: RegisterHotKey ويندوز بس — السكربت ده مابيتنفذش هنا.")
        print("SKIP (الحكم الحقيقي في جوب ويندوز)")
        return 0

    user32 = ctypes.windll.user32

    os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
    sys.path.insert(0, NATIVE)
    import zaynox_native as zn
    from PySide6.QtWidgets import QApplication

    app = QApplication.instance() or QApplication(sys.argv[:1])
    return run_checks(user32, lambda: zn.GlobalHotkey(), pump=app.processEvents)


if __name__ == "__main__":
    sys.exit(main())
