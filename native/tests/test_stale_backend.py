"""باك-إند قديم معلّق على البورت مينفعش النافذة الجديدة تتكلم معاه.

الفحص بيثبت:
1) نسخة مختلفة = قديم (stale)، نسخة زيها = مش قديم، ومفيش نسخة متوقعة = سلوك زي الأول.
2) install_version بتقرا .zaynox-version من مجلد التثبيت.
3) backend_start_sync لما تلاقي باك-إند قديم بيرد: بتقتله ومش بتـattach عليه.
"""
import importlib.util
import os
import sys
import tempfile

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")
spec = importlib.util.spec_from_file_location("zn", SRC)
zn = importlib.util.module_from_spec(spec)
sys.modules["zn"] = zn
spec.loader.exec_module(zn)

fails = []

if not zn.backend_is_stale("native-win-80", "native-win-65"):
    fails.append("نسخة مختلفة مش بتتحسب قديمة")
if zn.backend_is_stale("native-win-80", "native-win-80"):
    fails.append("نفس النسخة بتتحسب قديمة")
if zn.backend_is_stale("", "native-win-65"):
    fails.append("من غير نسخة متوقعة لازم يفضل السلوك القديم (attach)")

# 2) .zaynox-version من مجلد التثبيت
tmp = tempfile.mkdtemp()
exe = os.path.join(tmp, "Zaynox.exe")
open(exe, "w").close()
with open(os.path.join(tmp, ".zaynox-version"), "w", encoding="utf-8") as f:
    f.write("native-win-80\n")
old_frozen, old_exe = getattr(sys, "frozen", None), sys.executable
sys.frozen, sys.executable = True, exe
try:
    got = zn.install_version()
finally:
    sys.executable = old_exe
    if old_frozen is None:
        del sys.frozen
    else:
        sys.frozen = old_frozen
if got != "native-win-80":
    fails.append("install_version مقراتش النسخة: %r" % (got,))

# 3) باك-إند قديم بيرد على البورت
calls = {"killed": 0}
real_api, real_kill, real_version = zn.api, zn.kill_install_backends, zn.install_version
zn.api = lambda path, payload=None, timeout=5, port=None: ({"version": "native-win-65"}
                                                           if "/api/version" in path else {"ok": True})
zn.kill_install_backends = lambda: calls.__setitem__("killed", calls["killed"] + 1) or 1  # مش المفروض يتنادى
zn.install_version = lambda: "native-win-80"
try:
    res = zn.backend_start_sync("", 8899)
finally:
    zn.api, zn.kill_install_backends, zn.install_version = real_api, real_kill, real_version
if res.get("attached"):
    fails.append("اتـattach على باك-إند قديم: %r" % (res,))
if calls["killed"] != 0:
    fails.append("الباك-إند القديم اتقتل — ممكن يكون محرك نافذة تانية حية (kills=%d)" % calls["killed"])

if fails:
    print("FAIL")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("PASS")
