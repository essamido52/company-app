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

    def post(self, path, body):
        data = json.dumps(body).encode("utf-8")
        req = urllib.request.Request("http://127.0.0.1:%d%s" % (self.port, path), data=data,
                                     headers={"Content-Type": "application/json"}, method="POST")
        with urllib.request.urlopen(req, timeout=20) as r:
            return json.loads(r.read().decode("utf-8"))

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


def find_keyfile(home):
    """مكان master.key من غير تخمين: البرنامج بيكتبه في data/ (Paths.MasterKey)،
    وبنفحص config/ كمان لأن نسخ أقدم ممكن تكون كتبته هناك. بيرجع (المسار أو None،
    قائمة اللي اتفحص)."""
    cands = [os.path.join(home, "data", "master.key"), os.path.join(home, "config", "master.key")]
    for c in cands:
        if os.path.exists(c):
            print("master.key اتلقي في:", c)
            return c, cands
    return None, cands


def keyfile(home):
    found, cands = find_keyfile(home)
    if found is None:
        raise SystemExit("master.key مش موجود في أي مكان متوقع: " + " | ".join(cands))
    return found


def encrypt_once(srv):
    """تشغيل عملية تشفير حقيقية. loadMasterKey بيتنادى من مسارات التشفير مش من
    GET /api/settings، فمن غير الخطوة دي المفتاح مش بيتولد أصلًا."""
    srv.post("/api/gateway/key", {"key": "zx-test-gateway-key-1"})


def main():
    is_win = os.name == "nt"
    # على ويندوز المفتاح محمي بـDPAPI. على غير ويندوز مفيش DPAPI، فالسكربت بيشتغل
    # في «وضع بلا DPAPI» وبيتحقق من نفس المسار والرجوع الآمن بالشكل القديم (hex).
    # كده الجوب على ويندوز بيثبت الحماية، وتشغيله محليًا بيثبت المسار والمنطق.
    print("dpapi-secrets mode:", "DPAPI (windows)" if is_win else "بدون DPAPI (تحقق مسار ومنطق بس)")
    tmp = tempfile.mkdtemp(prefix="zxdpapi")
    exe = build(tmp)
    home = os.path.join(tmp, "home")
    os.makedirs(home, exist_ok=True)
    port = free_port()
    srv = Server(exe, home, port)
    try:
        # 1) المفتاح بيتولد محمي بـDPAPI وبيتفك على نفس الجهاز
        srv.start()
        encrypt_once(srv)
        srv.stop()
        raw = open(keyfile(home), "rb").read()
        if is_win:
            assert raw.startswith(b"dpapi1:"), "master.key مش محمي بـDPAPI: " + repr(raw[:16])
        else:
            assert len(raw.strip()) == 64, "شكل مفتاح التشفير غير متوقع: " + repr(raw[:16])
        first = raw
        srv.start()
        encrypt_once(srv)
        srv.stop()
        assert not os.path.exists(keyfile(home) + ".bak"), "البرنامج عمل مفتاح جديد على نفس الجهاز — يعني الفك فشل"

        # 2) بلوب متلاعب فيه: مايتفكش، والبرنامج بيرجع للأول بأمان
        blob = bytearray(first)
        for i in range(len(blob) - 8, len(blob) - 4):
            blob[i] ^= 0xFF
        open(keyfile(home), "wb").write(bytes(blob))
        srv.start()
        encrypt_once(srv)  # لسه بيرد = مفيش قفل في وش المستخدم
        srv.stop()
        assert os.path.exists(keyfile(home) + ".bak"), "الملف القديم ماتحفظش باسم .bak"
        second = open(keyfile(home), "rb").read()
        assert second != bytes(blob), "البرنامج ماعملش مفتاح جديد بعد بلوب مش مقروء"

        # 3) مفتاح من مجلد تاني (جهاز تاني): نفس السلوك الآمن
        # الحالة دي معناها DPAPI: بدون DPAPI مفتاح تاني شكله صالح زي مفتاحنا بالظبط
        # (hex)، فمفيش طريقة نميزه — وده بالظبط الفرق اللي DPAPI بيعمله.
        if not is_win:
            print("الحالة 3 محتاجة DPAPI (ويندوز): على المنصة دي مفيش تمييز بين مفتاح جهازنا ومفتاح جهاز تاني")
            print("PASS dpapi-secrets (بدون DPAPI: حالات 1 و2 بس)")
            return 0
        other = os.path.join(tmp, "other")
        os.makedirs(other, exist_ok=True)
        oport = free_port()
        osrv = Server(exe, other, oport)
        osrv.start()
        encrypt_once(osrv)
        osrv.stop()
        foreign = open(keyfile(other), "rb").read()
        open(keyfile(home), "wb").write(foreign)
        if os.path.exists(keyfile(home) + ".bak"):
            os.remove(keyfile(home) + ".bak")
        srv.start()
        encrypt_once(srv)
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
