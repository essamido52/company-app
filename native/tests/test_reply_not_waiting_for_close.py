"""173: الرد مايستناش قفل الاتصال.

على ويندوز: المحرك بعت الرد في 210 مللي، والواجهة مااعتبرتش الرد خلص غير بعد 83
ثانية (لأن السيرفر فضل ماسك الاتصال لحد ما خلص بناء الاقتراحات). دلوقتي أول ما
يوصل حدث النهاية اللي فيه الرد الكامل، الواجهة تقفل القراءة وترجع فورًا.
"""
import json
import os
import sys
import threading
import http.server
import time

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication

HOLD = 5.0  # السيرفر بيفضل ماسك الاتصال بعد الرد


class H(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *a):
        pass

    def do_POST(self):
        n = int(self.headers.get("Content-Length") or 0)
        self.rfile.read(n)
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream; charset=utf-8")
        self.send_header("Transfer-Encoding", "chunked")
        self.end_headers()

        def w(body):
            b = body.encode()
            self.wfile.write(("%x\r\n" % len(b)).encode() + b + b"\r\n")
            self.wfile.flush()

        w("data: " + json.dumps({"choices": [{"delta": {"content": "تم"}}]}, ensure_ascii=False) + "\n\n")
        w("event: done\ndata: " + json.dumps({"reply": "تم"}, ensure_ascii=False) + "\n\n")
        time.sleep(HOLD)          # زي بناء الاقتراحات اللي كان بيمسك الستريم
        try:
            self.wfile.write(b"0\r\n\r\n")
            self.wfile.flush()
        except Exception:
            pass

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
    t0 = time.monotonic()
    r = w._stream_send("p1", "ازيك")
    took = time.monotonic() - t0
    print("الرد رجع في %.2fs: %r" % (took, r))
    if not r or r.get("reply") != "تم":
        print("FAIL: الرد مش كامل")
        return 1
    if took > 1.5:
        print("FAIL: الواجهة استنت قفل الاتصال (%0.2fs من أصل %.0fs)" % (took, HOLD))
        return 1
    print("OK: الرد رجع على طول من غير ما يستنى قفل الاتصال")
    w.close()
    srv.shutdown()
    return 0


if __name__ == "__main__":
    sys.exit(main())
