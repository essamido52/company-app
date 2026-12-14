"""مفتاح التشفير مربوط بالجهاز (DPAPI) — تحقق حقيقي على ويندوز.

بيتشغّل في جوب ويندوز لوحده (مش جزء من السويت السريع):
    python3 native/tests/slow/test_dpapi_secrets.py

بيثبت تلات حاجات:
1) مفتاح اتشفر بـDPAPI بيتفك على نفس الجهاز: الملف بيبدأ بـdpapi1: والبرنامج
   بيقراه وبيشتغل عادي (لو الفك فشل، البرنامج كان هيعمل مفتاح جديد).
2) بلوب متلاعب فيه (زي بلوب جاي من جهاز تاني) مايتفكش، والبرنامج بيرجع للأول
   بأمان: بيشتغل، بيعمل مفتاح جديد، وبيسيب القديم باسم master.key.bak.
3) لو master.key اتنسخ من مجلد تاني (جهاز تاني)، نفس الحكاية: مفيش قفل في وش
   المستخدم، وفيه ملف .bak يتقاله عليه.
"""
import json
import os
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
NATIVE = os.path.dirname(os.path.dirname(HERE))
ROOT = os.path.dirname(NATIVE)
SRC = os.path.join(ROOT, "src")


def free_port():
    s = socket.socket()
    s.bind(("127.0.0.1", 0))
    p = s.getsockname()[1]
    s.close()
    return p


def build(dst):
    exe = os.path.join(dst, "zaynox.exe" if os.name == "nt" else "zaynox")
    r = subprocess.run(["go", "build", "-o", exe, "./cmd/zaynox"], cwd=SRC, capture_output=True, text=True)
    if r.returncode != 0:
        raise SystemExit("البناء فشل: " + r.stderr[-800:])
    return exe


class Server:
    def __init__(self, binary, home, port):
        self.binary, self.home, self.port, self.proc = binary, home, port, None

    def start(self):
        env = dict(os.environ)
        env.update({"COMPANYAPP_HOME": self.home, "COMPANYAPP_PORT": str(self.port),
                    "COMPANYAPP_NOBROWSER": "1"})
        self.proc = subprocess.Popen([self.binary], env=env,
                                     stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        deadline = time.time() + 60
        while time.time() < deadline:
            try:
                self.get("/api/settings")
                return True
            except Exception:
                if self.proc.poll() is not None:
                    raise SystemExit("المحرك وقف قبل ما يرد")
                time.sleep(0.4)
        raise SystemExit("المحرك ماردش في 60 ثانية")

    def get(self, path):
        with urllib.request.urlopen("http://127.0.0.1:%d%s" % (self.port, path), timeout=15) as r:
            return json.loads(r.read().decode("utf-8"))

    def stop(self):
        if self.proc and self.proc.poll() is None:
            self.proc.terminate()
            try:
                self.proc.wait(timeout=20)
            except subprocess.TimeoutExpired:
                self.proc.kill()
                self.proc.wait(timeout=10)


def keyfile(home):
    return os.path.join(home, "config", "master.key")


def main():
    if os.name != "nt":
        # على غير ويندوز مفيش DPAPI. السكربت بيقول ده صريح بدل ما يعدي كأنه نجح.
        print("SKIP dpapi-secrets: DPAPI على ويندوز بس (المنصة الحالية: %s)" % os.name)
        return 0
    tmp = tempfile.mkdtemp(prefix="zxdpapi")
    exe = build(tmp)
    home = os.path.join(tmp, "home")
    os.makedirs(home, exist_ok=True)
    port = free_port()
    srv = Server(exe, home, port)
    try:
        # 1) المفتاح بيتولد محمي بـDPAPI وبيتفك على نفس الجهاز
        srv.start()
        srv.get("/api/settings")
        srv.stop()
        raw = open(keyfile(home), "rb").read()
        assert raw.startswith(b"dpapi1:"), "master.key مش محمي بـDPAPI: " + repr(raw[:16])
        first = raw
        srv.start()
        srv.get("/api/settings")
        srv.stop()
        assert not os.path.exists(keyfile(home) + ".bak"), "البرنامج عمل مفتاح جديد على نفس الجهاز — يعني الفك فشل"

        # 2) بلوب متلاعب فيه: مايتفكش، والبرنامج بيرجع للأول بأمان
        blob = bytearray(first)
        for i in range(len(blob) - 8, len(blob) - 4):
            blob[i] ^= 0xFF
        open(keyfile(home), "wb").write(bytes(blob))
        srv.start()
        srv.get("/api/settings")  # لسه بيرد = مفيش قفل في وش المستخدم
        srv.stop()
        assert os.path.exists(keyfile(home) + ".bak"), "الملف القديم ماتحفظش باسم .bak"
        second = open(keyfile(home), "rb").read()
        assert second != bytes(blob), "البرنامج ماعملش مفتاح جديد بعد بلوب مش مقروء"

        # 3) مفتاح من مجلد تاني (جهاز تاني): نفس السلوك الآمن
        other = os.path.join(tmp, "other")
        os.makedirs(other, exist_ok=True)
        oport = free_port()
        osrv = Server(exe, other, oport)
        osrv.start()
        osrv.get("/api/settings")
        osrv.stop()
        foreign = open(keyfile(other), "rb").read()
        open(keyfile(home), "wb").write(foreign)
        if os.path.exists(keyfile(home) + ".bak"):
            os.remove(keyfile(home) + ".bak")
        srv.start()
        srv.get("/api/settings")
        srv.stop()
        assert os.path.exists(keyfile(home) + ".bak"), "مفتاح جهاز تاني ماعملش .bak"
        assert open(keyfile(home), "rb").read() != foreign, "البرنامج قبل مفتاح جهاز تاني زي ما هو"
    finally:
        try:
            srv.stop()
        except Exception:
            pass
        shutil.rmtree(tmp, ignore_errors=True)
    print("PASS dpapi-secrets")
    return 0


if __name__ == "__main__":
    sys.exit(main())
