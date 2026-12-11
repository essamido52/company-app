"""165: «ابدأ» على مشروع من غير SPEC مابيسكتش.

السيرفر بيرجّع سبب عربي واضح، والواجهة كانت بتكتب سطر عام وبعدها إعادة الرسم
بتمسحه، فالمستخدم شاف سكوت والزرار كأنه مابيعملش حاجة.
"""
import json
import os
import sys
import threading
import http.server

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication

WHY = "مفيش مواصفات للمشروع ده لسه"


class H(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *a):
        pass

    def _send(self, code, obj):
        b = json.dumps(obj, ensure_ascii=False).encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)

    def do_POST(self):
        n = int(self.headers.get("Content-Length") or 0)
        self.rfile.read(n)
        if self.path.startswith("/api/run/start"):
            # نفس شكل رد السيرفر: رسالة عربية واحدة فيها السبب
            self._send(400, {"error": {"message": WHY + "\nاللي ناقص بالترتيب:\n1) ملف المواصفات (SPEC.md)",
                                       "type": "gateway_error"}})
            return
        self._send(200, {})

    do_GET = do_POST


def main():
    srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), H)
    port = srv.server_address[1]
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    app = QApplication(sys.argv[:1])
    zn.PORT = str(port)
    zn.BASE = "http://127.0.0.1:%d" % port
    zn.set_boot_phase(False)
    w = zn.MainWindow()
    w.apply_theme("نهار Day")
    w.refresh = lambda *a, **k: None  # العيب المقاس هنا هو الرسالة، مش إعادة الرسم نفسها
    w.current_project = "p1"
    w.run_action("start")
    msg = w.ops.stateLbl.text()
    print("بعد الضغط:", msg[:120])
    if WHY not in msg:
        print("FAIL: سبب السيرفر مش ظاهر على الشاشة")
        return 1
    # إعادة الرسم زي اللي بيحصل كل شوية
    w.ops.render({}, "", {"state": {"status": "idle"}, "accepted": 0, "total": 0}, [], [])
    if WHY not in w.ops.stateLbl.text():
        print("FAIL: الرسالة اختفت مع أول إعادة رسم")
        return 1
    # وإعادة تانية كمان: لازم تفضل لحد ما المستخدم يعمل حاجة
    w.ops.render({}, "", {"state": {"status": "idle"}, "accepted": 0, "total": 0}, [], [])
    if WHY not in w.ops.stateLbl.text():
        print("FAIL: الرسالة اختفت في إعادة الرسم التانية")
        return 1
    # التحكم: من غير علامة التثبيت الرسالة بتتمسح (يعني الشرط اللي فوق هو اللي بيمنعها)
    w.ops._stickyKeep = False
    for _ in range(2):  # الرسمة الأولى بتفضّي الرسالة، والتانية بتكتب الحالة الحقيقية
        w.ops.render({}, "", {"state": {"status": "idle"}, "accepted": 0, "total": 0}, [], [])
    if WHY in w.ops.stateLbl.text():
        print("FAIL: التحكم ماراحش — التست مش بيثبت حاجة")
        return 1
    print("OK: سبب رفض التشغيل ظاهر وثابت عبر إعادة الرسم")
    w.close()
    srv.shutdown()
    return 0


if __name__ == "__main__":
    sys.exit(main())
