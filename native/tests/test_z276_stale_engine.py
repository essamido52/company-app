"""z276: النافذة ما تشتغلش على بورت تاني بهدوء لما تلاقي نسخة قديمة شغالة.

قبل كده: لو محرك قديم بيردّ بنسخة غير المتوقعة، النافذة كانت بتتخطى البورت
وتشغّل محركها على بورت تاني، والسطر في اللوج بس. المستخدم كان بيبقى عنده
نسختين شغالين ومش عارف. المطلوب بقى:
1) تحاول تقفل المحرك القديم لو مساره جوه مجلد التثبيت، وتاخد نفس البورت.
2) لو مقدرتش، تقول للمستخدم بالعربي إن فيه نسخة قديمة، وتقول على أنهي بورت
   هي شغالة هي (إشعار مش صامت).
3) الحالة العادية: مفيش إشعارات.

مفيش شبكة ومفيش ويندوز هنا: api وpopen_hidden وclose_stale_engine_on_port
كلهم بيستبدلوا بدوال وهمية.
"""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn

fails = []


def check(cond, msg):
    if not cond:
        fails.append(msg)


class FakeProc(object):
    def poll(self):
        return None


def run_case(answer_seq, closed):
    """بيشغّل backend_start_sync على سلسلة ردود /api/version محددة."""
    seq = list(answer_seq)
    calls = {"api": 0, "launch": 0}

    def fake_api(path, timeout=2, port=None):
        calls["api"] += 1
        if not seq:
            return {"version": "native-win-300-test", "backend_version": "native-win-300-test"}
        return seq.pop(0)

    def fake_popen(*a, **k):
        calls["launch"] += 1
        return FakeProc()

    kept = (zn.api, zn.popen_hidden, zn.expected_version, zn.close_stale_engine_on_port,
            zn.swap_probe_mode, zn.shot_mode, zn.swap_handed_off, zn.port_owner_pid)
    zn.api = fake_api
    zn.popen_hidden = fake_popen
    zn.expected_version = lambda: "native-win-300-test"
    zn.close_stale_engine_on_port = lambda port: closed
    zn.swap_probe_mode = lambda: False
    zn.shot_mode = lambda: False
    zn.swap_handed_off = lambda: False
    zn.port_owner_pid = lambda port: 0
    del zn.STARTUP_NOTICES[:]
    try:
        bp = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "zaynox_native.py")
        res = zn.backend_start_sync(bp, "8787")
    finally:
        (zn.api, zn.popen_hidden, zn.expected_version, zn.close_stale_engine_on_port,
         zn.swap_probe_mode, zn.shot_mode, zn.swap_handed_off, zn.port_owner_pid) = kept
    notices = list(zn.STARTUP_NOTICES)
    del zn.STARTUP_NOTICES[:]
    return res, notices, calls


def main():
    # 1) محرك قديم ماسك البورت ومقدرناش نقفله: إشعار واضح + بورت تاني
    res, notices, calls = run_case(
        answer_seq=[{"version": "native-win-299"}, {"version": "native-win-299"}, None],
        closed=(False, r"C:\Users\x\AppData\Local\Zaynox\_internal\zaynox-backend.exe"),
    )
    check(res.get("ok") is True, "الحالة 1: المفروض تشتغل على بورت تاني وتكمّل: %r" % (res,))
    check(res.get("port") == "8788", "الحالة 1: البورت التاني المفروض 8788: %r" % (res.get("port"),))
    check(any("نسخة قديمة" in n for n in notices), "الحالة 1: مفيش إشعار عن النسخة القديمة: %r" % (notices,))
    check(any("8787" in n for n in notices), "الحالة 1: الإشعار مش بيقول البورت القديم: %r" % (notices,))
    check(any("اقفلها" in n for n in notices), "الحالة 1: الإشعار مش بيقول للمستخدم يعمل إيه: %r" % (notices,))

    # 2) محرك قديم اتقفل بنجاح: نفس البورت، وإشعار إننا قفلناه
    res, notices, calls = run_case(
        answer_seq=[{"version": "native-win-299"}, None, {"version": "native-win-300-test",
                                                          "backend_version": "native-win-300-test"}],
        closed=(True, r"C:\Users\x\AppData\Local\Zaynox\_internal\zaynox-backend.exe"),
    )
    check(res.get("ok") is True, "الحالة 2: المفروض تشتغل: %r" % (res,))
    check(res.get("port") == "8787", "الحالة 2: المفروض تاخد نفس البورت 8787: %r" % (res.get("port"),))
    check(any("قفلتها" in n for n in notices), "الحالة 2: مفيش إشعار إنها قفلت القديم: %r" % (notices,))
    check(not any("بورت تاني" in n for n in notices), "الحالة 2: مفيش داعي لكلام عن بورت تاني: %r" % (notices,))

    # 3) الحالة العادية: مفيش محرك، مفيش إشعار
    res, notices, calls = run_case(
        answer_seq=[None, None, {"version": "native-win-300-test", "backend_version": "native-win-300-test"}],
        closed=(False, ""),
    )
    check(res.get("ok") is True, "الحالة 3: المفروض تشتغل: %r" % (res,))
    check(res.get("port") == "8787", "الحالة 3: المفروض البورت المطلوب: %r" % (res.get("port"),))
    check(not notices, "الحالة 3: المفروض مفيش أي إشعار: %r" % (notices,))
    check(calls["launch"] == 1, "الحالة 3: المفروض تشغّل محرك واحد: %r" % (calls,))

    # 3ب) محرك شغال وبيرد بنسختنا بالظبط: تتعلّق بيه زي الأول (مفيش إشعار)
    res, notices, _calls = run_case(
        answer_seq=[{"version": "native-win-300-test", "backend_version": "native-win-300-test"}],
        closed=(False, ""),
    )
    check(res.get("attached") is True, "الحالة 3ب: المفروض تتعلّق بالمحرك الشغال: %r" % (res,))
    check(not notices, "الحالة 3ب: المفروض مفيش إشعار: %r" % (notices,))

    # 4) مقارنة المسارات: الشكل المختصر وحالة الحروف والبادئة
    check(zn.same_install_path(r"C:\USERS\Runner\AppData\Local\Zaynox\zaynox-backend.exe",
                               r"c:\users\runner\AppData\Local\Zaynox"),
          "مقارنة المسار فشلت مع اختلاف حالة الحروف")
    check(zn.same_install_path(r"\\?\C:\Users\Runner\AppData\Local\Zaynox\_internal\zaynox-backend.exe",
                               r"C:\Users\Runner\AppData\Local\Zaynox"),
          "مقارنة المسار فشلت مع بادئة \\\\?\\\\")
    check(not zn.same_install_path(r"C:\Other\zaynox-backend.exe", r"C:\Users\Runner\AppData\Local\Zaynox"),
          "مقارنة المسار قبلت مسار بره مجلد التثبيت")

    if fails:
        for f in fails:
            print("FAIL:", f)
        sys.exit(1)
    print("z276 ok: 4/4")


main()
