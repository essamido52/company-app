"""إعادة تشغيل حقيقية للعملية: الإعدادات لازم تفضل، ولازم تتقرا من القرص.

مش جزء من السويت السريع (مش في tests/*.py). بيتشغّل في جوب لوحده:
    python3 native/tests/slow/test_restart_settings.py

اللي بيثبته:
1) حفظ إعداد، قتل العملية، تشغيل تاني → نفس القيمة.
2) تغيير ملف settings.json من برّه والعملية مقفولة، تشغيل تاني → البرنامج بياخد
   اللي على القرص. لو كان محتفظ بقيمة في الذاكرة، الاختبار ده بيفشل.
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


class Server:
    def __init__(self, binary, home, port):
        self.binary = binary
        self.home = home
        self.port = port
        self.proc = None

    def start(self):
        env = dict(os.environ)
        env["COMPANYAPP_HOME"] = self.home
        env["COMPANYAPP_PORT"] = str(self.port)
        env["COMPANYAPP_NOBROWSER"] = "1"
        self.proc = subprocess.Popen([self.binary], env=env,
                                     stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        deadline = time.time() + 40
        while time.time() < deadline:
            try:
                self.get("/api/settings")
                return True
            except Exception:
                if self.proc.poll() is not None:
                    raise SystemExit("المحرك وقف قبل ما يرد")
                time.sleep(0.4)
        raise SystemExit("المحرك ماردش في 40 ثانية")

    def get(self, path):
        with urllib.request.urlopen("http://127.0.0.1:%d%s" % (self.port, path), timeout=10) as r:
            return json.loads(r.read().decode("utf-8"))

    def post(self, path, body):
        data = json.dumps(body).encode("utf-8")
        req = urllib.request.Request("http://127.0.0.1:%d%s" % (self.port, path), data=data,
                                     headers={"Content-Type": "application/json"}, method="POST")
        with urllib.request.urlopen(req, timeout=10) as r:
            return json.loads(r.read().decode("utf-8"))

    def stop(self):
        if self.proc and self.proc.poll() is None:
            self.proc.terminate()
            try:
                self.proc.wait(timeout=15)
            except subprocess.TimeoutExpired:
                self.proc.kill()
                self.proc.wait(timeout=10)


def main():
    tmp = tempfile.mkdtemp(prefix="zxrestart")
    binary = os.path.join(tmp, "zaynox")
    build = subprocess.run(["go", "build", "-o", binary, "./cmd/zaynox"], cwd=SRC,
                           capture_output=True, text=True)
    if build.returncode != 0:
        raise SystemExit("البناء فشل: " + build.stderr[-800:])
    home = os.path.join(tmp, "home")
    os.makedirs(home, exist_ok=True)
    port = free_port()
    srv = Server(binary, home, port)
    try:
        srv.start()
        cur = srv.get("/api/settings")
        cur["redact_pii"] = False
        cur["semantic_cache"] = True
        cur["free_only"] = True
        srv.post("/api/settings", cur)
        srv.stop()

        srv = Server(binary, home, port)
        srv.start()
        after = srv.get("/api/settings")
        assert after["redact_pii"] is False, "redact_pii مارجعش بعد إعادة التشغيل"
        assert after["semantic_cache"] is True, "semantic_cache مارجعش بعد إعادة التشغيل"
        assert after["free_only"] is True, "free_only مارجعش بعد إعادة التشغيل"
        srv.stop()

        # تغيير من برّه: الملف هو الحقيقة، مش الذاكرة
        path = os.path.join(home, "data", "settings.json")
        on_disk = json.load(open(path, encoding="utf-8"))
        on_disk["free_only"] = False
        on_disk["redact_pii"] = True
        json.dump(on_disk, open(path, "w", encoding="utf-8"), ensure_ascii=False)
        srv = Server(binary, home, port)
        srv.start()
        third = srv.get("/api/settings")
        assert third["free_only"] is False, "البرنامج ماقراش free_only من القرص"
        assert third["redact_pii"] is True, "البرنامج ماقراش redact_pii من القرص"
        srv.stop()
    finally:
        srv.stop()
        shutil.rmtree(tmp, ignore_errors=True)
    print("PASS restart-settings")


if __name__ == "__main__":
    main()
