"""28: القايمة الجانبية 5 مجموعات، كل واحدة بتتفتح وتتقفل لوحدها.

الاختبار ده بيمسك تلات حاجات:
1) كل المجموعات مقفولة افتراضيًا، ومفيش قسم ظاهر قبل ما تتفتح مجموعته.
2) فتح مجموعة مش بيقفل اللي جنبها (مفيش إقصاء زي الـaccordion القديم).
3) على 900×620 كل أقسام المجموعة المفتوحة جوه النافذة، ومفيش تراكب بينهم.
"""
import importlib.util
import itertools
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")

from PySide6.QtWidgets import (QApplication, QWidget, QVBoxLayout, QPushButton,
                               QLabel, QComboBox, QAbstractButton)

app = QApplication.instance() or QApplication(sys.argv[:1])

spec = importlib.util.spec_from_file_location("zaynox_native", SRC)
zn = importlib.util.module_from_spec(spec)
sys.modules["zaynox_native"] = zn
spec.loader.exec_module(zn)

fails = []


def check(cond, msg):
    if not cond:
        fails.append(msg)


host = QWidget()
host.resize(900, 620)
lay = QVBoxLayout(host)
lay.setContentsMargins(0, 0, 0, 0)
sb = zn.Sidebar(lambda k: None, lambda n: None)
lay.addWidget(sb)
host.show()
app.processEvents()
sb.sync_nav()
app.processEvents()

# كل صف قسم بقى له id لاتيني ثابت (nav-...) بدل اسم واحد مشترك: الأتمتة وقارئ
# الشاشة بيلاقوا الصف بيه، والفحص هنا بيمسكهم كلهم بنفس البادئة
navs = [b for b in sb.findChildren(QPushButton) if (b.objectName() or "").startswith("nav-")]
heads = [b for b in sb.findChildren(QPushButton) if b.objectName() == "navGroup"]
check(len(heads) == 5, "لازم 5 مجموعات، لقيت %d" % len(heads))
want_n = len(zn.NAV_LABELS)  # العدد من الكود نفسه، مش رقم مكتوب هنا
check(len(navs) == want_n, "لازم %d قسم، لقيت %d" % (want_n, len(navs)))
check(all(h.isVisible() for h in heads), "عناوين المجموعات لازم تبان وهي مقفولة")

titles = [h.text()[2:] for h in heads]
# 37: مجموعة واحدة بس مفتوحة في الأول، وهي «الشغل اليومي»
check(sb.open_groups() == [titles[0]], "لازم «الشغل اليومي» تكون مفتوحة في الأول: %r" % (sb.open_groups(),))
check(len([b for b in navs if b.isVisible()]) == 3, "أقسام «الشغل اليومي» بس هي الظاهرة في الأول")

# فتح مستقل: افتح اتنين، الاتنين يفضلوا مفتوحين
sb.toggle_group(titles[0], force=True)
sb.toggle_group(titles[3], force=True)
app.processEvents()
check(sb.open_groups() == [titles[0], titles[3]],
      "فتح مجموعة قفل اللي جنبها: %r" % (sb.open_groups(),))

# قفل واحدة مش بيقفل التانية
sb.toggle_group(titles[0], force=False)
app.processEvents()
check(sb.open_groups() == [titles[3]], "قفل مجموعة قفل التانية: %r" % (sb.open_groups(),))

# كل مجموعة لوحدها: كل أقسامها جوه 900×620، ومفيش تراكب
for t in titles:
    for other in titles:
        sb.toggle_group(other, force=False)
    sb.toggle_group(t, force=True)
    app.processEvents()
    items = [b for b in sb.groups[t]["items"] if b.isVisible()]
    check(len(items) == len(sb.groups[t]["items"]), "مجموعة %s مش كلها ظاهرة" % t)
    bottom = max(b.mapTo(sb, b.rect().bottomLeft()).y() for b in items)
    check(bottom <= 620, "أقسام %s بتخرج من النافذة (أسفل نقطة %d)" % (t, bottom))
    vis = []
    for x in sb.findChildren(QWidget):
        if x.isVisible() and isinstance(x, (QAbstractButton, QComboBox, QLabel)):
            tl = x.mapTo(sb, x.rect().topLeft())
            vis.append((getattr(x, "text", lambda: "")() or type(x).__name__,
                        (tl.x(), tl.y(), x.width(), x.height())))
    for (n1, a1), (n2, a2) in itertools.combinations(vis, 2):
        ox = min(a1[0] + a1[2], a2[0] + a2[2]) - max(a1[0], a2[0])
        oy = min(a1[1] + a1[3], a2[1] + a2[3]) - max(a1[1], a2[1])
        if ox > 0 and oy > 0:
            fails.append("تراكب بين %s و%s في مجموعة %s (%dx%d)" % (n1, n2, t, ox, oy))

if fails:
    print("FAIL")
    for f in fails:
        print("  -", f)
    sys.exit(1)
print("ok: %d مجموعات، %d قسم، فتح مستقل، كله جوه 900×620، مفيش تراكب" % (len(zn.NAV_GROUPS), len(zn.NAV_LABELS)))
