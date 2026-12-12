"""175: الباك-إند ميت ≠ مفيش تشغيل.

لما نداء /api/run/state يفشل، الشاشة كانت بتعرض «مستني» و«مفيش تشغيل شغال» —
يعني تشغيل اتقطع في نصه كان بيبان سكوت. دلوقتي بتقول إن الباك-إند مش بيرد.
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

BEAT = {"pid": 4321, "ts": "2026-12-12T18:01:06+02:00", "runs": {"p1": "running"}}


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

    def do_GET(self):
        if self.path.startswith("/api/run/state"):
            self._send(200, {"state": {"project": "p1", "status": "running", "item": 1},
                             "accepted": 1, "total": 4, "backend": BEAT})
            return
        if self.path.startswith("/api/run/events"):
            self._send(200, [])
            return
        if self.path.startswith("/api/run/files"):
            self._send(200, [])
            return
        self._send(200, {})

    do_POST = do_GET


def main():
    app = QApplication(sys.argv[:1])
    zn.set_boot_phase(False)

    # 1) مفيش سيرفر خالص: لازم تبان رسالة إن الباك-إند مش بيرد
    zn.PORT = "1"
    zn.BASE = "http://127.0.0.1:1"
    w = zn.MainWindow()
    w.apply_theme("نهار Day")
    w.current_project = "p1"
    w._apply_refresh({"v": None, "projects": [], "_pre": {}})
    txt = w.ops.stateLbl.text()
    assert "مفيش رد من الباك-إند" in txt, "الشاشة ما قالتش إن الباك-إند مش بيرد: " + txt
    assert "مفيش تشغيل شغال" not in txt, "لسه بتقول مفيش تشغيل والباك-إند ميت: " + txt
    print("backend down ->", txt[:80])

    # 2) الباك-إند بيرد: الحالة الحقيقية + وقت آخر نبضة، ومفيش رسالة قطع
    srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), H)
    port = srv.server_address[1]
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    zn.PORT = str(port)
    zn.BASE = "http://127.0.0.1:%d" % port
    w._apply_refresh({"v": {"version": "x"}, "projects": [], "_pre": {
        "/api/run/state?project=p1": {"state": {"project": "p1", "status": "running", "item": 1},
                                      "accepted": 1, "total": 4, "backend": BEAT},
        "/api/run/events?project=p1&after=0": [],
        "/api/run/files?project=p1": [],
    }})
    txt = w.ops.stateLbl.text()
    assert "مفيش رد من الباك-إند" not in txt, "رسالة القطع ظهرت والباك-إند شغال: " + txt
    assert "آخر نبضة من الباك-إند" in txt, "مفيش وقت آخر نبضة: " + txt
    print("backend up ->", txt[:90])
    print("OK")


main()
