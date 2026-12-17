"""قفل النافذة يقفل محركاتها هي بس، ومش بيلمس محرك عملية تانية حية.

اللي حصل على ويندوز قبل كده: النافذة قفلت والـengine فضل شغال، فمساعد التبديل
فضل مستني pid حي. التصليح القديم كان بيقتل أي zaynox-backend.exe من مجلد
التثبيت، وده كان بيقتل محرك عملية تانية شغالة من نفس المجلد (سموك بيشغّل تصوير
ورا تصوير). العقد دلوقتي:
1) محرك النافذة نفسها (BACKEND_PROC) بيتقفل.
2) المحرك اللي النافذة شغّلته بيتسجل بالـpid، والقفل بالـpid ده بس.
3) محرك عملية تانية (مش مسجل عندنا) مايتلمسش خالص.
"""
import importlib.util
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")

spec = importlib.util.spec_from_file_location("zaynox_native", SRC)
zn = importlib.util.module_from_spec(spec)
sys.modules["zaynox_native"] = zn
spec.loader.exec_module(zn)

fails = []
calls = {"kill": 0, "term": 0}
killed_pids = []


class FakeProc:
    pid = 424242

    def terminate(self):
        calls["term"] += 1

    def wait(self, timeout=None):
        return 0


real_kill = zn.kill_install_backends
real_os_kill = os.kill


def fake_os_kill(pid, sig):
    killed_pids.append(pid)


# 1) النافذة شغّلت المحرك بنفسها: terminate + قتل بالـpid المسجل
zn.BACKEND_PROC = FakeProc()
zn.OUR_ENGINE_PIDS.clear()
zn.OUR_ENGINE_PIDS.add(424242)
if os.name != "nt":
    zn.os.kill = fake_os_kill
zn.shutdown_backend()
if calls["term"] != 1:
    fails.append("المحرك اللي النافذة شغّلته ماتقفلش")
if os.name != "nt":
    if killed_pids != [424242]:
        fails.append("القفل مالمسش الـpid بتاعنا بالظبط: %r" % (killed_pids,))
    zn.os.kill = real_os_kill

# 2) محرك عملية تانية: مش مسجل عندنا، فمايتلمسش
killed_pids[:] = []
calls["term"] = 0
zn.BACKEND_PROC = None
zn.OUR_ENGINE_PIDS.clear()
n = zn.kill_install_backends()
if n != 0:
    fails.append("قفل محرك مش بتاعنا: رجع %r" % (n,))
if killed_pids:
    fails.append("اتقتل محرك مش بتاع النافذة: %r" % (killed_pids,))

# 3) z276: مسار البورت القديم بقى يحاول يقفل المحرك القديم (لو مساره جوه مجلد
# التثبيت)، ولو مقدرش بيقول للمستخدم بصراحة — ممنوع التخطي الصامت.
src = open(SRC, encoding="utf-8").read()
if "close_stale_engine_on_port" not in src:
    fails.append("مسار الباك-إند القديم مابيحاولش يقفل المحرك القديم")
if "add_startup_notice" not in src:
    fails.append("مسار الباك-إند القديم بيتخطى البورت من غير ما يقول للمستخدم")
if "نسخة قديمة" not in src:
    fails.append("مفيش رسالة عربية للمستخدم عن النسخة القديمة")

# 4) القفل بينادي الفنكشن من main، مش سطر ميت
if "shutdown_backend()" not in src.split("def main(", 1)[1]:
    fails.append("main مش بينادي shutdown_backend، فالتصليح مش موصول")

zn.kill_install_backends = real_kill

if fails:
    for f in fails:
        print("FAIL:", f)
    raise SystemExit(1)
print("ok: النافذة بتقفل محركها هي بس، ومحرك عملية تانية مايتلمسش")
