"""مسار --shot ومسار التبديل: التصوير مش تسليم، والخروج الساكت ممنوع.

اللي حصل على الأرتيفاكت (ويندوز): عملية `--shot --page marketing` خرجت بكود 0،
من غير صورة ومن غير أي حرف في stderr. السبب: الإقلاع كان بيعتبر قفل تبديل حديث
+ مساعد حي تسليمة، ويخرج بكود 0 قبل ما التصوير يبدأ.

الاختبار بيثبت تلات حالات في عمليات منفصلة:
أ) قفل قديم + مساعد ميت  → البرنامج بيقلع ويصوّر عادي (كود 0 + صورة).
ب) قفل جديد + مساعد حي   → خروج بسبب مكتوب في اللوج وكود غير صفري (مش 0).
ج) نداء واحد بـ--pages سبع صفحات → سبع صور وكود 0.
د) قفل جديد + مساعد حي في وضع --shot → بيصوّر برضه، لأن التصوير مش تسليم.
"""
import os
import subprocess
import sys
import tempfile
import time

HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")
fails = []

CHILD = r'''
import importlib.util, os, sys
os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
spec = importlib.util.spec_from_file_location("zaynox_native", sys.argv[1])
zn = importlib.util.module_from_spec(spec)
sys.modules["zaynox_native"] = zn
spec.loader.exec_module(zn)
install, logp, alive = sys.argv[2], sys.argv[3], sys.argv[4] == "1"
zn.LOGPATH = logp
zn.install_dir = lambda: install
zn.swap_helper_alive = lambda: alive
sys.argv = ["zaynox_native.py"] + sys.argv[5:]
zn.main()
print("main returned without exiting", flush=True)
'''


def run_child(install, logp, alive, args, timeout=90):
    p = subprocess.run([sys.executable, "-c", CHILD, SRC, install, logp,
                        "1" if alive else "0"] + args,
                       capture_output=True, text=True, timeout=timeout)
    return p


def read_log(logp):
    try:
        return open(logp, encoding="utf-8").read()
    except Exception:
        return ""


tmp = tempfile.mkdtemp(prefix="zshot-")
home = os.path.join(tmp, "home")
os.makedirs(home, exist_ok=True)
os.environ["COMPANYAPP_HOME"] = home
os.environ["COMPANYAPP_NOBROWSER"] = "1"

# أ) قفل قديم + مساعد ميت: يقلع ويصوّر
install_a = os.path.join(tmp, "ZaynoxA")
lock_a = install_a + "-swap.lock"
open(lock_a, "w").write("1234 Mon")
old = time.time() - 600
os.utime(lock_a, (old, old))
out_a = os.path.join(tmp, "a.png")
log_a = os.path.join(tmp, "a.log")
p = run_child(install_a, log_a, False, ["--shot", out_a, "--page", "marketing", "--size", "900x620"])
if p.returncode != 0:
    fails.append("(أ) قفل قديم + مساعد ميت: كود الخروج %r (%s)" % (p.returncode, (p.stderr or "")[-300:]))
if not (os.path.exists(out_a) and os.path.getsize(out_a) > 0):
    fails.append("(أ) مفيش صورة مع قفل قديم (%s)" % (p.stdout or "")[-200:])
if "main returned without exiting" in (p.stdout or ""):
    fails.append("(أ) العملية رجعت من main بدل ما تصوّر وتخرج")

# ب) قفل جديد + مساعد حي (بدون --shot): يخرج بسبب مكتوب وكود غير صفري
install_b = os.path.join(tmp, "ZaynoxB")
lock_b = install_b + "-swap.lock"
open(lock_b, "w").write("1234 Mon")
log_b = os.path.join(tmp, "b.log")
p = run_child(install_b, log_b, True, [])
if p.returncode == 0:
    fails.append("(ب) قفل جديد + مساعد حي خرج بكود 0 بدل كود تبديل")
if p.returncode != 3:
    fails.append("(ب) كود الخروج مش 3: %r" % (p.returncode,))
if "exiting for the swap (real handoff" not in read_log(log_b):
    fails.append("(ب) مفيش سبب مكتوب في اللوج: %r" % read_log(log_b)[-200:])

# د) نفس القفل الجديد والمساعد الحي، بس في وضع --shot: بيصوّر
out_d = os.path.join(tmp, "d.png")
log_d = os.path.join(tmp, "d.log")
p = run_child(install_b, log_d, True, ["--shot", out_d, "--page", "home", "--size", "900x620"])
if p.returncode != 0:
    fails.append("(د) وضع --shot مع قفل جديد + مساعد حي خرج بكود %r (%s)"
                 % (p.returncode, (p.stderr or "")[-300:]))
if not (os.path.exists(out_d) and os.path.getsize(out_d) > 0):
    fails.append("(د) وضع --shot ماصوّرش مع وجود قفل تبديل")
if "shot mode: swap lock present" not in read_log(log_d):
    fails.append("(د) مفيش سطر في اللوج بيقول إن التصوير تجاهل التبديل: %r" % read_log(log_d)[-200:])

# ج) نداء واحد بسبع صفحات: سبع صور
pages = ["home", "project", "chat", "run", "quality", "marketing", "settings"]
shots = os.path.join(tmp, "shots")
log_c = os.path.join(tmp, "c.log")
p = run_child(os.path.join(tmp, "ZaynoxC"), log_c, False,
              ["--pages", ",".join(pages), "--shot-dir", shots, "--size", "900x620"])
if p.returncode != 0:
    fails.append("(ج) نداء الصفحات المتعددة خرج بكود %r (%s)" % (p.returncode, (p.stderr or "")[-300:]))
made = []
for pg in pages:
    f = os.path.join(shots, "page-%s.png" % pg)
    if os.path.exists(f) and os.path.getsize(f) > 0:
        made.append(pg)
if len(made) != len(pages):
    fails.append("(ج) صور ناقصة: %d من %d (%s)" % (len(made), len(pages),
                 [pg for pg in pages if pg not in made]))

if fails:
    print("FAIL:")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("ok: التصوير بيتجاهل التبديل، والخروج الساكت اتمنع (كود 3 + سبب في اللوج)، "
      "ونجح نداء واحد بـ%d صور" % len(pages))
