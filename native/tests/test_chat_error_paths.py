"""156: مسارات خطأ الشات: نص واحد نضيف، مفيش خطوة متضاربة، والمهلة تسمّي المزود.

العيوب اللي التست ده بيقفلها (من تشغيل حقيقي):
- رسالة المهلة كانت بتقول «مفيش رد من السيرفر» والمحرك شغال، وبعدها سطر أحمر
  بيودّي المستخدم للسجل في المكان الغلط.
- سطر الخطوة الجاية كان بيتضاف فوق خطوة السيرفر نفسها، فتطلع خطوتين متضاربتين
  («افتح صفحة الموديلات» و«استنى ثانيتين»).
- كارت المحرك كان بيدي مسار نسبي وجملة شرطية.
- جملة المزود البديل لازم توصل جوه الستريم نفسه (delta) مش بعد ما التوكنز تخلص.
"""
import os, sys, threading, time
os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from http.server import BaseHTTPRequestHandler, HTTPServer
from PySide6.QtWidgets import QApplication


def serve(handler_cls):
    srv = HTTPServer(("127.0.0.1", 0), handler_cls)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    return srv, "http://127.0.0.1:%d" % srv.server_address[1]


class Silent(BaseHTTPRequestHandler):
    """بيرد بالهيدرز وبعدها بيسكت: مزود مردش في الوقت."""
    def do_POST(self):
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("X-Gateway-Provider", "pollinations")
        self.end_headers()
        self.wfile.flush()
        time.sleep(7)  # أطول من أرضية المهلة (5 ثواني) عشان النداء يفشل بمهلة

    def log_message(self, *a):
        pass


class SilentNoHeader(BaseHTTPRequestHandler):
    """مزود مردش ومفيش اسم معروف: الرسالة ما تقولش «المزود» من غير اسم."""
    def do_POST(self):
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.end_headers()
        self.wfile.flush()
        time.sleep(7)

    def log_message(self, *a):
        pass


class FallbackSSE(BaseHTTPRequestHandler):
    """رد عادي وفيه سطر المزود البديل كـdelta جوه الستريم."""
    def do_POST(self):
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("X-Gateway-Provider", "openrouter")
        self.send_header("X-Zaynox-Fallback-From", "groq")
        self.end_headers()
        for piece in ("أهلا ", "بيك."):
            self.wfile.write(("data: " + '{"choices":[{"delta":{"content":"' + piece + '"}}]}' + "\n\n").encode())
        self.wfile.write(('data: {"choices":[{"delta":{"content":"\\n\\nالرد ده جه من مزود بديل (openrouter)."}}]}\n\n').encode())
        self.wfile.flush()

    def log_message(self, *a):
        pass


def main():
    bad = []
    app = QApplication(sys.argv[:1])

    # 1) مفيش خطوة تانية فوق خطوة السيرفر
    s = zn.next_step_for(503, "السبب: المفتاح مرفوض. الخطوة الجاية: افتح صفحة الموديلات.")
    if s:
        bad.append(("خطوة مكررة على خطوة السيرفر", s))
    if zn.next_step_for(503) != "السيرفر مش جاهز للطلب ده دلوقتي. استنى ثانيتين وابعت تاني.":
        bad.append(("خطوة 503 الافتراضية اتغيرت", zn.next_step_for(503)))

    # 2) الافتراضي خبر بمسار مطلق، مش شرط
    d = zn.next_step_for(0)
    if "لو المشكلة فضلت" in d:
        bad.append(("الخطوة الافتراضية لسه شرطية", d))
    if os.path.abspath(zn.LOGPATH) not in d:
        bad.append(("الخطوة الافتراضية مش مسار مطلق", d))

    # 3) كارت المحرك: مسار مطلق
    t = zn.engine_fail_text({"error": "backend binary not found"})
    if os.path.abspath(zn.LOGPATH) not in t:
        bad.append(("كارت المحرك فيه مسار نسبي", t))
    if "لو المشكلة فضلت" in t:
        bad.append(("كارت المحرك شرطي", t))

    # 4) المهلة: السبب بيسمّي المزود، والرسالة محلية (مش ادعاء إن المحرك واقف)
    srv, base = serve(Silent)
    old_base = zn.BASE
    try:
        zn.BASE = base
        w = zn.MainWindow()
        r = w._stream_send("proj", "مرحبا", deadline=time.monotonic() + 1.0)
        w.close()
    finally:
        zn.BASE = old_base
        srv.shutdown()
    if not isinstance(r, dict) or not r.get("error") or not r.get("local"):
        bad.append(("المهلة مش رسالة محلية", r))
    else:
        m = r["error"]
        print("timeout msg:", m[:90])
        if "pollinations" not in m:
            bad.append(("المهلة مش بتسمّي المزود", m))
        if "مفيش رد من السيرفر" in m:
            bad.append(("المهلة لسه بتتهم السيرفر", m))
        if "الخطوة الجاية" not in m:
            bad.append(("المهلة من غير خطوة", m))

    # 4b) من غير اسم مزود: مفيش «المزود» من غير اسم
    srv3, base3 = serve(SilentNoHeader)
    old_base = zn.BASE
    try:
        zn.BASE = base3
        w = zn.MainWindow()
        r3 = w._stream_send("proj", "مرحبا", deadline=time.monotonic() + 1.0)
        w.close()
    finally:
        zn.BASE = old_base
        srv3.shutdown()
    if not isinstance(r3, dict) or not r3.get("error"):
        bad.append(("مهلة من غير هيدر: مفيش رسالة", r3))
    else:
        m3 = r3["error"]
        print("unnamed timeout:", m3[:70])
        if m3.startswith("المزود ") and "مفيش مزود" not in m3:
            bad.append(("«المزود» من غير اسم", m3))
        if "مفيش مزود رد في الوقت المحدد" not in m3:
            bad.append(("الرسالة مش بتقول الحقيقة", m3))

    # 5) جملة المزود البديل بتيجي كـdelta جوه الستريم
    srv2, base2 = serve(FallbackSSE)
    old_base = zn.BASE
    try:
        zn.BASE = base2
        w = zn.MainWindow()
        r2 = w._stream_send("proj", "مرحبا")
        w.close()
    finally:
        zn.BASE = old_base
        srv2.shutdown()
    if not isinstance(r2, dict) or not r2.get("reply"):
        bad.append(("رد المزود البديل مش وصل", r2))
    elif "جه من مزود بديل (openrouter)" not in r2["reply"]:
        bad.append(("جملة المزود البديل مش في الرد", r2["reply"][-80:]))

    if bad:
        print("FAIL:", bad)
        return 1
    print("OK: نص واحد، مفيش خطوة متضاربة، المهلة بتسمّي المزود، وجملة البديل جوه الستريم")
    return 0


if __name__ == "__main__":
    sys.exit(main())
