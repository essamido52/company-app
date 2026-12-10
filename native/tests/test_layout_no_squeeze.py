"""مفيش قسم مكبوس: كل حاوية ارتفاعها >= اللي الـlayout بتاعها عايزه.

المرض: `_fit_sections` كان بيدي كل قسم ارتفاع ثابت محسوب قبل ما المحتوى يتحط،
فالكروت كانت بتتكبس: عنوان الكارت يتقطع من فوق، وآخر سطر جوه الكارت يتقص،
وسطر «آخر 14 يوم» يلزق في حد الكارت.

المقياس: لكل widget ظاهر عنده layout، لو
max(layout.sizeHint().height(), layout.minimumSize().height(), sizeHint().height())
أكبر من height() بفرق أكتر من 3 بكسل، يبقى المحتوى جواه مقصوص.

القياس ده هو اللي بيرصد القص اللي بيتشاف بالعين. مقاييس تانية بتغلط:
sizeHint بتاع QLabel الملفوف بيرجع سطر واحد، وheightForWidth رجّع 34px لنص
محتاج 391px، والاتنين بيدوا صفر على شاشة مقصوصة.
"""
import os
import sys
from pathlib import Path

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

from PySide6.QtWidgets import QApplication, QWidget, QAbstractScrollArea

import zaynox_native as zn

app = QApplication.instance() or QApplication(sys.argv[:1])
fails = []
PAGES = ["home", "project", "chat", "run", "quality", "marketing", "settings"]


def pump(n=20):
    for _ in range(n):
        app.processEvents()


def squeezed(root):
    out = []
    for c in root.findChildren(QWidget):
        if not c.isVisible() or isinstance(c, QAbstractScrollArea):
            continue
        if c.objectName() == "qt_scrollarea_viewport":
            continue
        lay = c.layout()
        if lay is None:
            continue
        want = max(lay.sizeHint().height(), lay.minimumSize().height(),
                   c.sizeHint().height())
        over = want - c.height()
        if over > 3:
            out.append((c.objectName() or type(c).__name__, c.height(), want, over))
    out.sort(key=lambda r: -r[3])
    return out


def check(w, where):
    for k in PAGES:
        w.goto(k)
        pump(20)
        for name, h, want, over in squeezed(w.nav_pages[k])[:4]:
            fails.append("%s/%s: %s ارتفاعه %d والمحتوى عايز %d (+%d)"
                         % (where, k, name, h, want, over))


def window():
    w = zn.MainWindow()
    w.apply_theme("نهار Day")
    w.resize(900, 620)
    w.show()
    pump()
    return w


# ١) المحرك لسه بيقوم
zn.set_boot_phase(True)
zn.PORT, zn.BASE = "9", "http://127.0.0.1:9"
w = window()
w._restore_geom()
pump()
check(w, "starting")

# ٢) المحرك فشل
w._backend_ready({"ok": False, "error": "engine did not start on any port: "
                  "[WinError 10061] No connection could be made because the target "
                  "machine actively refused it (8787)"})
pump()
check(w, "failed")
w.close()

if fails:
    print("FAIL %d" % len(fails))
    for f in fails[:12]:
        print("  " + f)
    sys.exit(1)
print("OK: مفيش حاوية مكبوسة في 7 صفحات × حالتين")
