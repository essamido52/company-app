"""165: انتظار المزود المجاني بيبان على الشاشة.

المزود المجاني بيسمح بطلب كل ٤٦ ثانية، والانتظار ده كان ساكت تمامًا: المستخدم شاف
٩٤ ثانية على الشاشة والمزود رد في 247ms. دلوقتي المحرك بيبعت الحدث قبل ما يستنى،
والواجهة بتكتب سطر واحد يقول إيه اللي بيستنى، والرد بيكمل عادي بعده.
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

NOTE = "المزود المجاني بيسمح بطلب كل ٤٦ ثانية. فاضل 46 ثانية وبنبعت."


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

        def w(obj):
            b = ("data: " + json.dumps(obj, ensure_ascii=False) + "\n\n").encode()
            self.wfile.write(("%x\r\n" % len(b)).encode() + b + b"\r\n")
            self.wfile.flush()

        w({"wait": {"sec": 46, "why": "gap", "note": NOTE}})
        w({"choices": [{"delta": {"content": "أ"}}]})
        w({"choices": [{"delta": {"content": "ب"}}]})
        done = ("event: done\ndata: " + json.dumps({"reply": "أب"}, ensure_ascii=False) + "\n\n").encode()
        self.wfile.write(("%x\r\n" % len(done)).encode() + done + b"\r\n")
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
    seen = []
    w.chatDelta.connect(lambda piece: seen.append(piece))
    r = w._stream_send("p1", "ازيك")
    for _ in range(20):  # الإشارة بتوصل في حلقة الأحداث، مش على طول
        app.processEvents()
    if not r or r.get("reply") != "أب":
        print("FAIL: الرد ماتأثرش بالحدث: %r" % (r,))
        return 1
    if not seen:
        print("FAIL: مفيش أجزاء وصلت")
        return 1
    if not getattr(w, "_waitNote", None):
        print("FAIL: سطر الانتظار مش متسجل، يعني _slow_note هيمسحه بعد 20 ثانية")
        return 1
    note_at_first = w.chat.errLine.text()
    print("السطر بعد الرد:", note_at_first[:80])
    if NOTE not in note_at_first:
        print("FAIL: سطر الانتظار مش ظاهر على الشاشة قبل الرد")
        return 1
    # والحدث مش خطأ: مفيش علامة تحذير على السطر
    if "⚠" in note_at_first:
        print("FAIL: الانتظار اتعرض كخطأ")
        return 1
    print("OK: انتظار المزود المجاني بان على الشاشة والرد كمّل بعده")
    w.close()
    srv.shutdown()
    return 0


if __name__ == "__main__":
    sys.exit(main())
