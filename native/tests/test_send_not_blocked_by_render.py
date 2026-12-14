"""170: الإرسال مايتعلّقش بخلصان الرسم.

على ويندوز: الرد وصل في 252 مللي، وأول رسم بعد الإرسال جه بعد 82 ثانية، والمستخدم
شاف 90 ثانية انتظار. التست ده بيحاكي رسم تقيل (1.5 ثانية) وبينادي المسار الحقيقي
(send_msg + خيط + حلقة أحداث) ويقيس من لحظة الإرسال لأول ما الرد يظهر على الشاشة.
"""
import json
import os
import tempfile
import sys
import threading
import http.server
import time

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtCore import QTimer
from PySide6.QtWidgets import QApplication

HEAVY = 1.5  # ثواني: رسم تقيل زي اللي على ويندوز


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

        def w(obj, event=None):
            body = ("event: " + event + "\n" if event else "") + "data: " + json.dumps(obj, ensure_ascii=False) + "\n\n"
            b = body.encode()
            self.wfile.write(("%x\r\n" % len(b)).encode() + b + b"\r\n")
            self.wfile.flush()

        time.sleep(0.3)  # الرد بيوصل والرسم لسه شغال (زي ما حصل: نداء 252 مللي)
        w({"choices": [{"delta": {"content": "تمام"}}]})
        w({"reply": "تمام"}, event="done")
        self.wfile.write(b"0\r\n\r\n")
        self.wfile.flush()

    do_GET = do_POST


def run_once(skip):
    srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), H)
    port = srv.server_address[1]
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    app = QApplication.instance() or QApplication(sys.argv[:1])
    zn.PORT = str(port)
    zn.BASE = "http://127.0.0.1:%d" % port
    zn.set_boot_phase(False)
    w = zn.MainWindow()
    w.apply_theme("نهار Day")
    w.current_project = "p1"
    w._skip_render_while_sending = skip
    # رسم تقيل زي ويندوز: الرسم هو اللي بيمسك خيط الواجهة
    heavy = {"on": True}

    def slow_apply(data):
        if heavy["on"]:
            time.sleep(HEAVY)

    w._apply_refresh = slow_apply
    w._fetch = lambda proj: {}
    marks = {}
    orig_done = w._on_send_done

    def done(payload):
        # اللحظة اللي الرد فيها بقى في إيد خيط الواجهة: دي اللي المستخدم مستنيها
        marks.setdefault("done_at", time.monotonic() - marks["t0"])
        return orig_done(payload)
    try:
        w.sendDone.disconnect()
    except Exception:
        pass
    w.sendDone.connect(done)

    def poll():
        if "done_at" in marks:
            marks["shown"] = marks["done_at"]
            app.quit()
            return
        if time.monotonic() - marks["t0"] > 15:
            app.quit()
            return
        QTimer.singleShot(50, poll)

    marks["t0"] = time.monotonic()
    marks["log"] = os.path.join(tempfile.gettempdir(), "z170-log-%s.txt" % ("skip" if skip else "render"))
    zn.LOGPATH = marks["log"]
    open(marks["log"], "w").close()
    # نقيس تجميد خيط الواجهة من النبضة نفسها، ونعرف بدأ إمتى بالنسبة للإرسال
    beats = []

    def beat():
        now = time.monotonic()
        gap = now - getattr(w, "_ui_beat", now)
        w._ui_beat = now
        if gap > 1.2:
            beats.append((now - gap - marks["t0"], gap))
        w._on_ui_beat()
    try:
        w._ui_beat_timer.timeout.disconnect()
    except Exception:
        pass
    w._ui_beat_timer.timeout.connect(beat)
    w.send_msg("ازيك")
    # زي البرنامج: الرسم بيحصل على مؤقت جوه حلقة الأحداث، مش قبلها
    QTimer.singleShot(0, lambda: w.refresh())
    QTimer.singleShot(50, poll)
    app.exec()
    w._skip_render_while_sending = True
    w.close()
    srv.shutdown()
    # بس التجليد اللي بدأ قبل ما الرد يظهر (وقت الإرسال). اللي بعده هو رسم بعد الرد.
    shown = marks.get("shown") or 0
    # التجميد اللي خلص قبل ما الرد يوصل = كان بيأخّر الإرسال. اللي بعد كده هو رسم بعد الرد.
    marks["freezes"] = [(round(st, 2), int(g * 1000)) for st, g in beats if st + g < shown]
    marks["reply"] = w.chat._streamBuf if hasattr(w.chat, "_streamBuf") else ""
    return marks


def main():
    app = QApplication.instance() or QApplication(sys.argv[:1])
    before = run_once(False)
    after = run_once(True)
    print("قبل: تجميد وقت الإرسال = %d، أطول تجميد = %s" % (
        len(before["freezes"]), (before["freezes"][-1] if before["freezes"] else "مفيش")))
    print("بعد: تجميد وقت الإرسال = %d" % len(after["freezes"]))
    print("الرد في الحالتين: %r / %r" % (before["reply"], after["reply"]))
    print("من الإرسال لحد ما الرد يوصل لخيط الواجهة: قبل %.2fs / بعد %.2fs" % (
        before.get("shown") or -1, after.get("shown") or -1))
    if before["reply"] != "تمام" or after["reply"] != "تمام":
        print("FAIL: الرد ماظهرش")
        return 1
    if not after.get("shown") or not before.get("shown"):
        print("FAIL: مفيش قياس")
        return 1
    # المقياس اللي يهم: الرد بيوصل لخيط الواجهة إمتى. قبل كان مستني الرسم يخلص.
    if after["shown"] > before["shown"] * 0.5:
        print("FAIL: الرد لسه مستني الرسم (قبل %.2fs / بعد %.2fs)" % (before["shown"], after["shown"]))
        return 1
    print("OK: وقت الإرسال مابقاش فيه تجميد لخيط الواجهة")
    return 0


if __name__ == "__main__":
    sys.exit(main())
