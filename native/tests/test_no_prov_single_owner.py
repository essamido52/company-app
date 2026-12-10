"""فقاعة «مفيش مزود» ليها مالك واحد ومكان واحد.

153: الناشر لقط فقاعة قديمة فضلت في الشات بعد الرندر، ومش متتبعة في _noProv.
التنضيف القديم كان بيمشي على المرجع، فأي فقاعة اتعملت من غير ما تتخزن في المرجع
كانت تفضل في الـlayout للأبد. المالك دلوقتي خاصية على الـwidget نفسه
(znNoProv)، فالتنضيف بيلاقيها سواء كانت متتبعة أو لا.
"""
import os
import sys
from pathlib import Path

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

from PySide6.QtWidgets import QApplication, QLabel

import zaynox_native as zn

app = QApplication.instance() or QApplication(sys.argv[:1])
fails = []


def pump(n=15):
    for _ in range(n):
        app.processEvents()


def no_prov(chat):
    return [lb for lb in chat.findChildren(QLabel) if lb.property("znNoProv")]


zn.set_boot_phase(False)
zn.PORT, zn.BASE = "9", "http://127.0.0.1:9"
w = zn.MainWindow()
w.apply_theme("نهار Day")
w.resize(900, 620)
w.show()
pump()
w.timer.stop()
w.refresh = lambda *a, **k: None
w.goto("chat")
pump()

# ١) مالك واحد: نداءين ورا بعض = فقاعة واحدة
w.chat.show_no_provider()
pump()
w.chat.show_no_provider()
pump()
if len(no_prov(w.chat)) != 1:
    fails.append("نداءين لـshow_no_provider عملوا %d فقاعة" % len(no_prov(w.chat)))

# ٢) فقاعة غير متتبعة: نحاكي المسار اللي عملها من غير ما يخزنها في _noProv
w.chat._noProv = None
pump()
if not no_prov(w.chat):
    fails.append("محاكاة الفقاعة غير المتتبعة مااتعملتش")

# ٣) الرندر بينضف كل الفقاعات، متتبعة أو لا
msgs = [{"who": "user", "text": "رسالة", "ts": "2026-12-10T10:00:00"}]
w.chat.render(msgs, True)
pump()
left = no_prov(w.chat)
if left:
    fails.append("بعد الرندر: %d فقاعة «مفيش مزود» لسه في الشات" % len(left))
if getattr(w.chat, "_noProv", None) is not None:
    fails.append("بعد الرندر: _noProv لسه شايل مرجع")

# ٤) وبعد الرندر، فقاعة جديدة واحدة بس لما نحتاجها
w.chat.show_no_provider()
pump()
if len(no_prov(w.chat)) != 1:
    fails.append("بعد الرندر: العدد %d مش 1" % len(no_prov(w.chat)))

if fails:
    print("FAIL %d" % len(fails))
    for f in fails:
        print("  " + f)
    sys.exit(1)
print("OK: فقاعة «مفيش مزود» مالك واحد، والتنضيف بيلاقيها بالخاصية مش بالمرجع")
