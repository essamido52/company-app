"""اختبار انتماء الخيوط: ممنوع أي لمس للواجهة من خيط غير خيط الواجهة.

السيناريو اللي وقّع النافذة على GitHub (segfault + «QObject::setParent: Cannot
set parent, new parent is in a different thread»): نداء للسيرفر بيفشل من خيط
العامل (إرسال رسالة أو توليد خطة)، ومعالج الفشل بيلمس QLabel في نفس الخيط.

بيتشغّل بـ: python3 native/tests/test_thread_affinity.py
بيرجع 0 لو نضيف، و1 لو Qt طلعت أي تحذير عن خيط مختلف أو الرسالة ماوصلتش.
"""
import os
import sys
import threading
import traceback
import urllib.error

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, ".."))

import zaynox_native as Z  # noqa: E402
from PySide6.QtCore import qInstallMessageHandler  # noqa: E402
from PySide6.QtWidgets import QApplication  # noqa: E402

messages = []


def handler(mode, ctx, msg):
    messages.append(msg)


def main():
    qInstallMessageHandler(handler)
    app = QApplication.instance() or QApplication(sys.argv[:1])
    Z.PORT = "1"
    Z.BASE = "http://127.0.0.1:1"

    win = Z.MainWindow()
    win.resize(900, 620)
    win.show()
    win.apply_theme("نهار Day")
    app.processEvents()

    # فشل نداء من خيط عامل، زي ما بيحصل في send_msg و gen_plan
    err = urllib.error.HTTPError("http://127.0.0.1:1/api/rules/set", 400, "Bad Request", {},
                                 __import__("io").BytesIO(
                                     b'{"error":{"message":"\xd8\xa7\xd8\xb3\xd9\x85 \xd8\xba\xd9\x8a\xd8\xb1 \xd8\xb5\xd8\xa7\xd9\x84\xd8\xad"}}'))

    def worker():
        try:
            raise err
        except urllib.error.HTTPError as e:
            # نفس مسار api(): معالج الفشل بيتنادى من الخيط ده
            body = e.read().decode("utf-8", "replace")
            Z.LAST_ERROR = {"status": int(e.code), "text": Z.server_error_text(body),
                            "path": "/api/rules/set", "body": body, "network": False}
            Z._report_api_error("/api/rules/set")

    t = threading.Thread(target=worker, name="zx-test-worker")
    t.start()
    t.join()
    for _ in range(10):
        app.processEvents()

    bad = [m for m in messages if "different thread" in m.lower()]
    got = getattr(win, "last_api_error", "") or ""
    print("qt messages:", len(messages), "| different-thread:", len(bad))
    print("error shown in UI:", bool(got), "|", got[:90])
    if bad:
        for m in bad[:3]:
            print("BAD:", m)
        return 1
    if "اسم غير صالح" not in got and "اسم" not in got:
        print("FAIL: رسالة السيرفر ماوصلتش للواجهة")
        return 1
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception:
        traceback.print_exc()
        sys.exit(1)
