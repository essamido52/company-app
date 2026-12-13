"""193: زر البحث عن مزودين وموديلات مجانية، ومفتاح «مجاني بس» في الإعدادات.

الزر بيشغّل /api/models/discover-free وبيعرض النتيجة بأرقام مفهومة، والمفتاح
بيتحفظ في free_only على السيرفر — والاتنين بنفس ستايل الصفحة، من غير صفحة جديدة.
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

RESULT = {"catalog_providers": 42, "matched": 2, "candidates": 3,
          "working": ["groq/llama-3.1-8b-instant"], "failed": ["acme/dead-model (404 no such model)"]}
POSTED = {}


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
        body = self.rfile.read(n)
        if self.path.startswith("/api/models/discover-free"):
            self._send(200, RESULT)
            return
        if self.path.startswith("/api/settings"):
            try:
                POSTED.update(json.loads(body.decode("utf-8") or "{}"))
            except Exception:
                pass
            self._send(200, {"ok": True})
            return
        self._send(200, {})

    def do_GET(self):
        if self.path.startswith("/api/settings"):
            self._send(200, {"redact_pii": True, "semantic_cache": False, "free_only": True})
            return
        self._send(200, {})


def wait_for(fn, ms=5000, app=None):
    # حلقة الأحداث لازم تدور، لأن الرد بيترجع للواجهة بـQTimer.singleShot
    end = time.time() + ms / 1000.0
    while time.time() < end:
        if app is not None:
            app.processEvents()
        if fn():
            return True
        time.sleep(0.05)
    return False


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
    page = w.models
    # 1) الزر موجود وبيشغّل الاكتشاف ويعرض أرقام مفهومة
    assert page.discBtn.text().startswith("ابحث عن مزودين"), page.discBtn.text()
    page.discBtn.click()
    # النداء بيتعمل على خيط تاني، فلازم نستنى الرد يوصل قبل أي تأكيد
    import time as _t
    _t.sleep(1.0)
    assert wait_for(lambda: "اتطابق" in page.discLbl.text(), app=app), page.discLbl.text()
    txt = page.discLbl.text()
    assert "اتطابق 2 مزود من 42" in txt, txt
    assert "اتضاف وشغال: 1" in txt, txt
    assert "اتقفل: 1" in txt, txt
    assert "groq/llama-3.1-8b-instant" in txt, txt
    assert "dead-model" in txt, txt
    assert page.discBtn.isEnabled(), "الزر فضل مقفول بعد النتيجة"
    print("discovery label ->", txt.replace("\n", " | ")[:160])

    # 2) مفتاح «مجاني بس» في الإعدادات، والقيمة بتيجي من السيرفر
    w.sett.render(None, None, {"redact_pii": True, "semantic_cache": False, "free_only": True})
    assert w.sett.freeChk.isChecked(), "المفتاح مش متظبط من قيمة السيرفر"
    w.sett.freeChk.setChecked(False)
    w.settings_save()
    assert POSTED.get("free_only") is False, POSTED
    print("settings free_only ->", POSTED.get("free_only"))
    print("OK")


main()
