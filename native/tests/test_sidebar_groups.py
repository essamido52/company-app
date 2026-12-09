"""خريطة الصفحات السبع: كل قسم قديم موجود جوه صفحته، ومفيش وظيفة ضاعت.

كان الاختبار ده بيمسك المجموعات الخمس (فتح مستقل، مفيش إقصاء). بعد التقسيمة
بقى المطلوب يتأكد إن القايمة 7 صفحات مسطحة، وكل صفحة قديمة اتحولت لقسم جوه
صفحة من السبع بنفس الاسم، وإن مفيش صفحة قديمة اتسابت بره الخريطة.
"""
import importlib.util
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")

from PySide6.QtWidgets import QApplication, QPushButton

app = QApplication.instance() or QApplication(sys.argv[:1])

spec = importlib.util.spec_from_file_location("zaynox_native", SRC)
zn = importlib.util.module_from_spec(spec)
sys.modules["zaynox_native"] = zn
spec.loader.exec_module(zn)

fails = []


def check(cond, msg):
    if not cond:
        fails.append(msg)


# 1) الخريطة نفسها: 7 صفحات، أسماء زي ما مو وافق
want = ["الرئيسية", "المشروع", "الشات", "التشغيل", "الجودة", "التسويق", "الإعدادات"]
got = [t for _k, t, _s in zn.NAV_SECTIONS]
check(got == want, "خريطة الصفحات مش السبع المتفق عليها: %r" % (got,))
check([lbl for _k, lbl in zn.NAV_FLAT] == want, "أسماء القايمة مش زي خريطة الصفحات")
check(zn.NAV_GROUPS == (), "لسه فيه مجموعات بتتفتح وتتقفل: %r" % (zn.NAV_GROUPS,))

# 2) كل صفحة قديمة بقت قسم في صفحة واحدة بس
seen = {}
for pkey, _title, sections in zn.NAV_SECTIONS:
    for old, stitle, _sub in sections:
        if old in seen:
            fails.append("القسم %r متكرر في صفحتين (%s و%s)" % (old, seen[old], pkey))
        seen[old] = pkey
        if not stitle.strip():
            fails.append("%s: قسم من غير عنوان" % old)

w = zn.MainWindow()
w.resize(1044, 740)
w.show()
app.processEvents()
w.apply_theme("نهار Day")
app.processEvents()

# 3) كل صفحة قديمة مسجلة ومربوطة بصفحة من السبع
for old in w.pages:
    if old not in w.page_alias:
        fails.append("الصفحة القديمة %r مش مربوطة بصفحة من السبع" % old)
    elif w.page_alias[old] not in w.nav_pages:
        fails.append("%r مربوطة بصفحة مش موجودة: %r" % (old, w.page_alias[old]))

# 4) كل قسم فعلاً جوه الصفحة بتاعته، بنفس العنوان
for pkey, title, sections in zn.NAV_SECTIONS:
    wrap = w.nav_pages.get(pkey)
    if wrap is None:
        fails.append("صفحة %r مش موجودة في النافذة" % pkey)
        continue
    if not sections:
        continue
    for old, stitle, _sub in sections:
        if stitle not in getattr(wrap, "sections", {}):
            fails.append("%s: قسم %r مش موجود جوه الصفحة" % (pkey, stitle))
        if w.pages.get(old) is not None and w.page_alias.get(old) != pkey:
            fails.append("%r متوقع في %r وطلع في %r" % (old, pkey, w.page_alias.get(old)))

# 5) القايمة: 7 صفوف بس، ومفيش عناوين مجموعات
navs = [b for b in w.sidebar.findChildren(QPushButton) if (b.objectName() or "").startswith("nav-")]
heads = [b for b in w.sidebar.findChildren(QPushButton) if b.objectName() == "navGroup"]
check(len(heads) == 0, "لسه فيه عناوين مجموعات في السايدبار: %d" % len(heads))
check(len(navs) == 7, "لازم 7 صفوف في القايمة، لقيت %d" % len(navs))
check(sorted(k for k, _l in zn.NAV_FLAT) == sorted(w.sidebar.nav), "مفاتيح القايمة مش مطابقة للخريطة")

w.close()
if fails:
    print("FAIL")
    for f in fails:
        print("  -", f)
    sys.exit(1)
print("ok: 7 صفحات، %d قسم قديم كلهم جوه صفحاتهم، مفيش مجموعة ولا وظيفة ضايعة" % len(seen))
