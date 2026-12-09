"""صفحة «العدة والقدرات» موجودة في النافذة، وشرحها مرة واحدة فوق القسم.

كان العيب: الويب عنده صفحة kit (فيها أزرار «ثبّت») والنافذة مكنتش فيها الصفحة
خالص، فالمستخدم مش شايفها ولا شايف الأزرار. الاختبار بيمسك:
1) «العدة والقدرات» في القايمة وجوه مجموعة «الإدارة».
2) زرارها بيفتح الصفحة من القايمة نفسها.
3) سطر الشرح ظاهر مرة واحدة فوق قسم المثبّتات، ومش مكرر جوه كل صف.
4) كل صف فيه الاسم والرخصة والزرار/الحالة بس، وشرح الأداء الخاصة بكل أداة
   (note) في التولتيب بتاع الصف والزرار، مش سطر ظاهر متكرر.
5) الأداة المتثبتة بتظهر «متثبتة» مش زرار تثبيت.
"""
import importlib.util
import os
import sys
import time

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")

from PySide6.QtWidgets import QApplication, QLabel, QPushButton

app = QApplication.instance() or QApplication(sys.argv[:1])
spec = importlib.util.spec_from_file_location("zaynox_native", SRC)
zn = importlib.util.module_from_spec(spec)
sys.modules["zaynox_native"] = zn
spec.loader.exec_module(zn)

fails = []


def pump(n=6):
    for _ in range(n):
        app.processEvents()
        time.sleep(0.02)


HINT = "بيثبّت الأداة دي على الجهاز · دوس مرة واحدة"
RUNBOOK = {"elements": {"kit": {"label:ثبّت": HINT, "*": "سطر عام"}}}
INSTALLERS = [
    {"id": "python", "name": "Python 3", "category": "language", "license": "PSF",
     "note": "تحليل وأتمتة", "installed": True, "available": True},
    {"id": "nmap", "name": "Nmap", "category": "security", "license": "GPL",
     "note": "مسح شبكة", "installed": False, "available": True},
    {"id": "x", "name": "أداة مش متاحة", "category": "security", "license": "-",
     "note": "", "installed": False, "available": False, "why": "مش متاحة على النظام ده"},
]
SKILLS = {"skills": [{"ID": "soc", "Title": "تحليل SOC"}], "packs": 5, "entries": 84}
TOOLS = {"tools": [{"ID": "subnet", "Name": "حاسبة الشبكات", "Online": False,
                    "Placeholder": "192.168.1.0/24", "ExtraLabel": ""}]}

# 1) القايمة: 7 صفحات مسطحة، و«العدة والقدرات» قسم جوه «الإعدادات»
labels = dict(zn.NAV_LABELS)
if labels.get("settings") != "الإعدادات":
    fails.append("صفحة «الإعدادات» مش في أسماء القايمة: %r" % (labels.get("settings"),))
sections = {k: [s[1] for s in ss] for k, _t, ss in zn.NAV_SECTIONS}
if "العدة والقدرات" not in sections.get("settings", []):
    fails.append("«العدة والقدرات» مش قسم جوه «الإعدادات»: %r" % (sections.get("settings"),))

# 2) الصفحة نفسها
page = zn.KitPage()
page.resize(900, 620)
page.show()
pump()
page.render(SKILLS, TOOLS["tools"], INSTALLERS, RUNBOOK)
pump()

rows = []
for i in range(page.instBox.count()):
    w = page.instBox.itemAt(i).widget()
    if w is not None:
        rows.append(w)
if len(rows) != len(INSTALLERS):
    fails.append("عدد صفوف المثبّتات %d مش %d" % (len(rows), len(INSTALLERS)))

install_btns = 0
for w in rows:
    # الزرار بقى فيه اسم الأداة: «ثبّت <اسم>» — مفيش اتنين بنفس النص
    btns = [b for b in w.findChildren(QPushButton) if b.text().strip().startswith("ثبّت")]
    labels_txt = [l.text() for l in w.findChildren(QLabel)]
    name = labels_txt[0] if labels_txt else "?"
    if btns:
        install_btns += 1
        # الشرح العام بقى مرة واحدة للقسم كله، ومش متكرر تحت كل صف
        if HINT in labels_txt:
            fails.append("سطر الشرح متكرر جوه صف «%s» — المفروض مرة واحدة للقسم" % name)
        # وشرح الأداة نفسها (note) في التولتيب بتاع الزرار والصف
        row = [it for it in INSTALLERS if it["name"] == name]
        note = (row[0].get("note") or "") if row else ""
        tip = btns[0].toolTip()
        if not tip.strip():
            fails.append("زرار «ثبّت» بتاع «%s» من غير تولتيب" % name)
        if note and note not in tip:
            fails.append("تولتيب زرار «%s» مش فيه شرح الأداة %r: %r" % (name, note, tip))
        if note and note in labels_txt:
            fails.append("شرح الأداة ظاهر كسطر جوه صف «%s» — المفروض في التولتيب بس" % name)
        nm_tips = [l.toolTip() for l in w.findChildren(QLabel)]
        if note and not any(note in t for t in nm_tips):
            fails.append("اسم «%s» مش عليه تولتيب فيه شرح الأداة: %r" % (name, nm_tips))
    elif "متثبتة" not in labels_txt and "مش متاحة" not in " ".join(labels_txt):
        fails.append("صف «%s» مش فيه زرار ولا حالة واضحة: %r" % (name, labels_txt))
if install_btns != 1:
    fails.append("عدد أزرار «ثبّت» %d، والمتوقع 1 (المتاح غير المتثبت)" % install_btns)
# والشرح ظاهر مرة واحدة فوق القسم
if HINT not in page.instHint.text():
    fails.append("شرح القسم مش ظاهر مرة واحدة: %r" % page.instHint.text())
if not page.instHint.isVisible():
    fails.append("سطر شرح القسم مش ظاهر")

# 3) الفتح من القايمة
zn.PORT = 9  # بورت مقفول: أي نداء بيفشل بسرعة ومش محتاجين سيرفر للاختبار
try:
    win = zn.MainWindow()
    win.resize(900, 620)
    win.show()
    pump()
    if "kit" not in win.pages:
        fails.append("الصفحة مش مسجلة في صفحات النافذة")
    win.goto("kit")
    pump()
    if win.current_key != "kit" or not win.kit.isVisible():
        fails.append("فتح «العدة والقدرات» جوه «الإعدادات» مش شغال")
    win.close()
except Exception as e:
    fails.append("بناء النافذة فشل: %s" % e)

if fails:
    print("فشل:")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("ناجح: «العدة والقدرات» بتفتح من الزرار، الشرح مرة واحدة فوق القسم، وشرح كل أداة في التولتيب")
