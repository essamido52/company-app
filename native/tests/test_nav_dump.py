"""ملف layout-debug-nav.txt جزء من التشغيل: سطر لكل صف بصيغة «الاسم y=<رقم> ok|CLIPPED».
سموك الناشر بيتنقل بالضغط على الـy ده، فأي سطر ناقص بيوقف التنقل."""
import os, re, sys, tempfile, importlib.util
os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
os.environ["ZAYNOX_LAYOUT_DEBUG"] = "1"
home = tempfile.mkdtemp(prefix="navdump-")
os.environ["COMPANYAPP_HOME"] = home
from PySide6.QtWidgets import QApplication
from PySide6.QtCore import QTimer

app = QApplication.instance() or QApplication(sys.argv[:1])
spec = importlib.util.spec_from_file_location("zn", os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "zaynox_native.py"))
zn = importlib.util.module_from_spec(spec); sys.modules["zn"] = zn; spec.loader.exec_module(zn)

fails = []
w = zn.MainWindow(); w.resize(1044, 740); w.show(); app.processEvents(); w.apply_theme("نهار Day")
w._dump_nav_rows()
path = os.path.join(home, "layout-debug-nav.txt")
if not os.path.exists(path):
    fails.append("الملف مش موجود: " + path)
else:
    rows = [l for l in open(path, encoding="utf-8").read().splitlines() if l.strip()]
    seen = {}
    for line in rows:
        m = re.match(r"^(\S.*?)\s+y=(-?\d+)\s+(ok|CLIPPED)$", line)
        if not m:
            fails.append("سطر مش بالصيغة: %r" % line)
            continue
        seen[m.group(1).strip()] = int(m.group(2))
    for key in ("chat", "marketing"):
        label = dict(zn.NAV_LABELS)[key]
        if label not in seen:
            fails.append("الصف %r مش في الملف" % label)
        elif not isinstance(seen[label], int):
            fails.append("الصف %r من غير y" % label)
    if len(rows) < len(zn.NAV_LABELS):
        fails.append("عدد الصفوف %d أقل من عدد الصفحات %d" % (len(rows), len(zn.NAV_LABELS)))

if fails:
    print("FAIL")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("PASS")
