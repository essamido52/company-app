"""قفل النافذة لازم يقفل المحرك معاها.

اللي حصل على ويندوز: النافذة قفلت والـengine فضل شغال، فمساعد التبديل فضل
مستني pid حي والتبديل ما بدأش. النافذة كانت بتعمل terminate() على المحرك اللي
هي شغّلته بنفسها بس؛ لو كانت اتعلّقت بمحرك قديم، محدش بيقفله.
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


def fake_kill():
    calls["kill"] += 1
    return 1


class FakeProc:
    def terminate(self):
        calls["term"] += 1


real_kill = zn.kill_install_backends
zn.kill_install_backends = fake_kill

# 1) النافذة شغّلت المحرك بنفسها: الاتنين بيتقفلوا
zn.BACKEND_PROC = FakeProc()
zn.shutdown_backend()
if calls["term"] != 1:
    fails.append("المحرك اللي النافذة شغّلته ماتقفلش")
if calls["kill"] != 1:
    fails.append("مفيش قتل لأي محرك شغال من مجلد التثبيت")

# 2) النافذة اتعلّقت بمحرك قديم (BACKEND_PROC = None): لازم برضه يتقفل
calls["kill"] = calls["term"] = 0
zn.BACKEND_PROC = None
zn.shutdown_backend()
if calls["kill"] != 1:
    fails.append("محرك مش تابع للنافذة فضل شغال بعد القفل")

# 3) القفل بينادي الفنكشن من main، مش سطر ميت
src = open(SRC, encoding="utf-8").read()
if "shutdown_backend()" not in src.split("def main(", 1)[1]:
    fails.append("main مش بينادي shutdown_backend، فالتصليح مش موصول")

zn.kill_install_backends = real_kill

if fails:
    for f in fails:
        print("FAIL:", f)
    raise SystemExit(1)
print("ok: النافذة بتقفل المحرك معاها في الحالتين")
