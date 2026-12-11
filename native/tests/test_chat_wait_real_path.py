"""166: سطر انتظار المزود المجاني لازم يبان على الشاشة في المسار الحقيقي.

send_msg بيقرا الستريم على خيط تاني، وأي تحديث للودجت من الخيط ده مش مضمون.
التست ده بيمشي بنفس المسار (send_msg + خيط + حلقة أحداث)، مش بينادي _stream_send
مباشرة، فبيمسك العيب اللي مابانش في تست الخيط الواحد.
"""
import json
import os
import sys
import threading
import time
import http.server

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtCore import QTimer
from PySide6.QtWidgets import QApplication

NOTE = "المزود المجاني بيسمح بطلب كل ٤٦ ثانية. فاضل 46 ثانية وبنبعت."
SEEN = {"note": "", "reply": "", "tick": ""}


class H(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *a):
        pass

    def do_POST(self):
        n = int(self.headers.get("Content-Length") or 0)
        self.rfile.read(n)
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream; charset=utf-8")
        self.send_header("X-Gateway-Provider", "pollinations")
        self.send_header("Transfer-Encoding", "chunked")
        self.end_headers()

        def w(obj, event=None):
            body = ""
            if event:
                body += "event: " + event + "\n"
            body += "data: " + json.dumps(obj, ensure_ascii=False) + "\n\n"
            b = body.encode()
            self.wfile.write(("%x\r\n" % len(b)).encode() + b + b"\r\n")
            self.wfile.flush()

        w({"wait": {"sec": 46, "why": "gap", "note": NOTE}})
        time.sleep(1.4)  # زي انتظار المزود الحقيقي: الفريم بييجي قبل الرد بوقت
        w({"choices": [{"delta": {"content": "أ"}}]})
        w({"reply": "أب"}, event="done")
        self.wfile.write(b"0\r\n\r\n")
        self.wfile.flush()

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
    w.refresh = lambda *a, **k: None
    w.current_project = "p1"
    w.chatDelta.connect(lambda piece: SEEN.__setitem__("reply", SEEN["reply"] + piece))

    ticks = {"n": 0}

    def poll():
        ticks["n"] += 1
        line = w.chat.errLine.text()
        if NOTE in line and not SEEN["note"]:
            SEEN["note"] = line
        # 166: السطر لازم يفضل حي وبيعيد العد، مش يظهر مرة ويتمسح
        if "فاضل" in line and "٤٦" in line and line != SEEN["note"]:
            SEEN["tick"] = line
        if SEEN["reply"] and not getattr(w, "_sending", False):
            app.quit()
            return
        if ticks["n"] > 200:  # 10 ثواني مهلة
            app.quit()
            return
        QTimer.singleShot(50, poll)

    w.send_msg("ازيك")
    QTimer.singleShot(50, poll)
    app.exec()

    print("سطر الانتظار اللي شافه المستخدم:", (SEEN["note"] or "<مفيش>")[:90])
    print("عدّاد حي:", (SEEN["tick"] or "<مفيش>")[:90])
    print("الرد:", SEEN["reply"])
    if NOTE not in SEEN["note"]:
        print("FAIL: سطر الانتظار مش ظاهر على الشاشة في المسار الحقيقي")
        return 1
    if not SEEN["tick"]:
        print("FAIL: السطر مش بيتحدث بعدّاد، يعني بيتمسح أو بيسكت")
        return 1
    if SEEN["reply"] != "أ":
        print("FAIL: الرد ماتأثرش")
        return 1
    print("OK: سطر الانتظار بان في المسار الحقيقي (send_msg + خيط) والرد كمّل")
    w.close()
    srv.shutdown()
    return 0


if __name__ == "__main__":
    sys.exit(main())
