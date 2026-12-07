"""سطر نتيجة التثبيت: المسار الحقيقي بس، ومفيش «في» زيادة ولا مسار من سطر تاني.

اللي حصل: السطر طلع «اتثبت Go — تم التثبيت في usr/local/bin//ffmpeg/ في»،
لأن الكود كان بياخد آخر سطر من الخرج مش السطر اللي فيه المسار.
"""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, HERE)

import zaynox_native as zn  # noqa: E402

fails = []
cases = [
    ("Go", "تم التثبيت في /usr/local/bin/go\nاتعمل symlink\nتم", "اتثبت Go — /usr/local/bin/go"),
    ("Go", "تم التثبيت في C:\\tools\\go\\", "اتثبت Go — C:\\tools\\go"),
    ("Go", "", "اتثبت Go"),
    ("Rust", "بيثبّت...\nخلص", "اتثبت Rust"),
    ("Go", "تم التثبيت في /usr/local/bin//ffmpeg/ في", "اتثبت Go — /usr/local/bin/ffmpeg"),
]
for name, msg, want in cases:
    got = zn._install_done_line(name, msg)
    if got != want:
        fails.append("%r -> %r، المفروض %r" % (msg, got, want))
    if " في" in got:
        fails.append("فيه «في» زيادة: %r" % got)
    if "//" in got:
        fails.append("سلاش مكرر: %r" % got)

if fails:
    print("FAIL")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("PASS")
