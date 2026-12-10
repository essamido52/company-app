"""كل رنة --shot لازم تقفل المحرك اللي شغّلته، وما تسيبش محرك وراها.

اللي حصل على ويندوز: مسار --shot كان بيخرج من غير shutdown_backend، فكل رنة
بتسيب محرك شغال على بورت وعلى مجلد البيانات. بعد 4-6 رنات الرنات بقت تتصرّف
غير كده (بورتات ماسكة، محركات قديمة، قتل متبادل).

الاختبار بيشغّل 7 رنات تصوير ورا بعض، كل رنة بتصوّر سبع صفحات، بمحرك وهمي
بيشتغل من نفس الشجرة (بايثون بيخدم /api/version). بعد كل رنة عدد عمليات
المحرك لازم يبقى صفر، وكود الخروج صفر.
"""
import os
import stat
import subprocess
import sys
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")
PAGES = ["home", "project", "chat", "run", "quality", "marketing", "settings"]
fails = []

tmp = tempfile.mkdtemp(prefix="znoleak-")
home = os.path.join(tmp, "home")
os.makedirs(home, exist_ok=True)

engine = os.path.join(tmp, "fake_engine.py")
with open(engine, "w", encoding="utf-8") as fh:
    fh.write('''#!%s
import json, os
from http.server import BaseHTTPRequestHandler, HTTPServer

class H(BaseHTTPRequestHandler):
    def do_GET(self):
        if not self.path.startswith("/api/version"):
            # أي مسار تاني: 404 فاضي، عشان التطبيق يمشي في مسار «مفيش بيانات»
            # العادي بدل ما ياخد رد غلط على شكل قايمة
            self.send_response(404)
            self.send_header("Content-Length", "0")
            self.end_headers()
            return
        body = json.dumps({"version": "0.12.4", "ok": "fake"}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def do_POST(self):
        n = int(self.headers.get("Content-Length") or 0)
        self.rfile.read(n)
        self.do_GET()
    def log_message(self, *a):
        pass

port = int(os.environ.get("COMPANYAPP_PORT") or 8890)
HTTPServer(("127.0.0.1", port), H).serve_forever()
''' % sys.executable)
os.chmod(engine, os.stat(engine).st_mode | stat.S_IEXEC | stat.S_IXGRP | stat.S_IXOTH)


def engine_count():
    out = subprocess.run(["pgrep", "-fc", engine], capture_output=True, text=True)
    try:
        return int((out.stdout or "0").strip() or 0)
    except Exception:
        return 0


before = engine_count()
if before != 0:
    fails.append("فيه محرك شغال قبل ما نبدأ: %d" % before)

for i in range(7):
    shots = os.path.join(tmp, "shots%d" % i)
    env = dict(os.environ, COMPANYAPP_HOME=home, COMPANYAPP_NOBROWSER="1",
               QT_QPA_PLATFORM="offscreen")
    p = subprocess.run([sys.executable, SRC, "--pages", ",".join(PAGES),
                        "--shot-dir", shots, "--size", "900x620",
                        "--backend", engine, "--port", str(8910 + i)],
                       capture_output=True, text=True, timeout=180, env=env)
    if p.returncode != 0:
        fails.append("رنة %d خرجت بكود %r (%s)" % (i + 1, p.returncode, (p.stderr or "")[-200:]))
    made = [pg for pg in PAGES if os.path.exists(os.path.join(shots, "page-%s.png" % pg))]
    if len(made) != len(PAGES):
        fails.append("رنة %d: %d صور من %d" % (i + 1, len(made), len(PAGES)))
    left = engine_count()
    if left != 0:
        fails.append("رنة %d سيبت %d محرك شغال" % (i + 1, left))

if fails:
    print("FAIL:")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("ok: 7 رنات تصوير ورا بعض، كل واحدة 7 صور، وصفر محرك مسكون بعد كل رنة")
