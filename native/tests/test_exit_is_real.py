"""إثبات إن الخروج عند التسليم خروج عملية حقيقي، مش إخفاء نافذة.

بنشغّل عملية بايثون منفصلة، بتلاقي قفل تبديل حديث، وبتنادي exit_for_swap زي ما
النافذة بتعمل بالظبط، وبعدها بنتأكد إن الـpid نفسه بقى مش موجود.
"""
import os
import subprocess
import sys
import tempfile
import time

HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")
tmp = tempfile.mkdtemp()
install = os.path.join(tmp, "Zaynox")
open(install + "-swap.lock", "w").write("1 Mon")

child = r'''
import importlib.util, os, sys
os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
spec = importlib.util.spec_from_file_location("zaynox_native", sys.argv[1])
zn = importlib.util.module_from_spec(spec)
sys.modules["zaynox_native"] = zn
spec.loader.exec_module(zn)
zn.LOGPATH = sys.argv[2]
zn.install_dir = lambda: sys.argv[3]
print("pid", os.getpid(), flush=True)
assert zn.swap_handed_off(), "the fresh lock must count as a handoff"
zn.exit_for_swap()
print("still alive", flush=True)   # never printed: the process must be gone
'''
logp = os.path.join(tmp, "native.log")
p = subprocess.Popen([sys.executable, "-c", child, SRC, logp, install],
                     stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
out = p.stdout.read()
p.wait(timeout=60)
fails = []
if "still alive" in out:
    fails.append("exit_for_swap رجع والكود كمّل: العملية ماخرجتش")
if p.returncode != 3:
    fails.append("كود الخروج مش 3 (كود التبديل): %r (%s)" % (p.returncode, out[-300:]))
# الـpid بقى مش موجود بعد wait
try:
    os.kill(p.pid, 0)
    fails.append("العملية لسه موجودة بعد الخروج (pid %d)" % p.pid)
except ProcessLookupError:
    pass
except PermissionError:
    pass  # نادر على بعض الأنظمة؛ الـreturncode كفاية
try:
    log = open(logp, encoding="utf-8").read()
except OSError:
    log = ""
if "exiting for the swap (real handoff" not in log:
    fails.append("سطر الخروج مش مكتوب في اللوج: %r" % log[-200:])

if fails:
    for f in fails:
        print("FAIL:", f)
    raise SystemExit(1)
print("ok: الخروج عند التسليم بيقتل العملية فعلًا (pid %d)" % p.pid)
