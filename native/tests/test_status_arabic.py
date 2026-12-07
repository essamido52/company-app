"""حالة التشغيل بتتعرض عربي بس، وأي حالة مش معروفة بتقول «حالة غير معروفة».

D08: «failed» كانت بتطلع خام بالإنجليزي لأن الجدول مكانش فيه المفتاح، والاحتياطي
كان بيرجّع النص الخام نفسه.
"""
import os
import re
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, HERE)

import zaynox_native as zn  # noqa: E402
from PySide6.QtWidgets import QApplication  # noqa: E402

app = QApplication.instance() or QApplication(sys.argv[:1])
fails = []

LATIN = re.compile(r"[A-Za-z]")
page = zn.OpsPage()
page.resize(1044, 740)
page.show()

KNOWN = ("running", "working", "done", "idle", "pending", "waiting", "queued",
         "blocked", "paused", "stopped", "failed", "error", "paused_for_budget")
UNKNOWN = ("something_new_from_server", "", "FAILED", "failed ", "غير معروف")

for st in KNOWN + UNKNOWN:
    page.render({}, "now", {"state": {"status": st}}, [], [], {})
    app.processEvents()
    pill = page.statePill
    if pill is None or not pill.text().strip():
        fails.append("مفيش شارة حالة لـ%s" % st)
        continue
    txt = pill.text()
    if LATIN.search(txt):
        fails.append("الحالة %s بتظهر إنجليزي: %r" % (st, txt))
    if st in UNKNOWN and "غير معروفة" not in txt:
        fails.append("الحالة المجهولة %r لازم تقول «حالة غير معروفة»: %r" % (st, txt))
    if st in KNOWN and "غير معروفة" in txt:
        fails.append("الحالة المعروفة %r ليها مقابل عربي ومكانش لازم تقع على الاحتياطي" % (st,))
    if st == "failed" and "فشل" not in txt:
        fails.append("failed لازم تبقى «فشل»: %r" % txt)

page.close()
if fails:
    print("FAIL")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("PASS")
