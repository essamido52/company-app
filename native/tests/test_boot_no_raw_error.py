"""أول فتحة: مفيش نص خطأ خام ولا رقم بورت بيوصل للشاشة.

المرض اللي التست بيمسكه: `_restore_geom` بينادي الـapi قبل ما المحرك يقوم، فكان
المستخدم بيشوف «[WinError 10061] No connection could be made…» ورقم البورت جوه
كارت الرئيسية، والملاحظة الطويلة كانت تتحط جوه شريحة الحالة فتتراكب مع اللي جنبها.

المطلوب دلوقتي: وقت الإقلاع النداء بيتأجل بصمت، والخطأ يظهر بس لو المحرك فشل
فعلًا، وبجملة عربي واحدة. والشريحة كلمة قصيرة والشرح سطر تحت الشرائح.
"""
import os
import re
import sys
from pathlib import Path

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

from PySide6.QtWidgets import QApplication, QLabel, QLineEdit, QPushButton

import zaynox_native as zn

app = QApplication.instance() or QApplication(sys.argv[:1])
fails = []

# نص تقني ممنوع يوصل للشاشة في أي حالة
BAD = re.compile(r"\[WinError|No connection|Connection refused|\b8[0-9]{3}\b")


def pump(n=12):
    for _ in range(n):
        app.processEvents()


def screen_texts(w):
    out = [x.text() for x in w.findChildren(QLabel) if x.isVisible()]
    out += [b.text() for b in w.findChildren(QPushButton) if b.isVisible()]
    out += [e.placeholderText() for e in w.findChildren(QLineEdit) if e.isVisible()]
    out += [e.toolTip() for e in w.findChildren(QLineEdit) if e.isVisible()]
    return [t for t in out if (t or "").strip()]


def check_no_raw(w, where):
    for t in screen_texts(w):
        if BAD.search(t):
            fails.append("%s: نص تقني على الشاشة: %r" % (where, t[:90]))


# ---------------------------------------------------------------- الحالة ١: المحرك لسه بيقوم
zn.set_boot_phase(True)
zn.PORT, zn.BASE = "9", "http://127.0.0.1:9"      # بورت مقفول: نفس حالة أول فتحة
w = zn.MainWindow()
w.apply_theme("نهار Day")
w.resize(900, 620)
w.show()
pump()
w._restore_geom()                                  # نداء الواجهة وقت الإقلاع
pump()
if w.home.chips["status"].text() != "بيجهز":
    fails.append("وقت الإقلاع: الشريحة %r مش كلمة قصيرة «بيجهز»" % (w.home.chips["status"].text(),))
if not w.home.noteLbl.isVisible() or "بيجهز" not in w.home.noteLbl.text():
    fails.append("وقت الإقلاع: ملاحظة الحالة مش ظاهرة تحت الشرائح (%r)" % (w.home.noteLbl.text(),))
if not getattr(w, "_geomPending", False):
    fails.append("وقت الإقلاع: المقاس المحفوظ ماتأجلش (كان المفروض يتنفذ بعد ما المحرك يجهز)")
if getattr(w, "last_api_error", ""):
    fails.append("وقت الإقلاع: فشل النداء وصل لسطر أخطاء المستخدم: %r" % (w.last_api_error[:80],))
check_no_raw(w, "وقت الإقلاع")

# ---------------------------------------------------------------- الحالة ٢: المحرك فشل فعلًا
w._backend_ready({"ok": False, "error": "engine did not start on any port: "
                  "[WinError 10061] No connection could be made because the target machine "
                  "actively refused it (8787)"})
pump()
if w.home.chips["status"].text() != "واقف":
    fails.append("فشل المحرك: الشريحة %r مش «واقف»" % (w.home.chips["status"].text(),))
_note = w.home.noteLbl.text()
if not w.home.noteLbl.isVisible() or not _note.strip():
    fails.append("فشل المحرك: مفيش سطر شرح تحت الشرائح")
if BAD.search(_note):
    fails.append("فشل المحرك: الشرح فيه تفاصيل تقنية: %r" % (_note[:90],))
if "السجل" not in _note:
    fails.append("فشل المحرك: الشرح مش بيقول التفاصيل فين: %r" % (_note[:90],))
check_no_raw(w, "فشل المحرك")

# ---------------------------------------------------------------- الحالة ٣: المحرك شغال
w.home.render([{"name": "p", "total": 0, "accepted": 0}], True, "1.0")
pump()
if w.home.chips["status"].text() != "شغال":
    fails.append("شغال: الشريحة %r مش «شغال»" % (w.home.chips["status"].text(),))
if w.home.noteLbl.isVisible():
    fails.append("شغال: سطر الشرح لسه ظاهر من غير سبب")
check_no_raw(w, "شغال")
w.close()

# ---------------------------------------------------------------- ٤: جملة الفشل نفسها
zn.LAST_ERROR = {"status": 0, "path": "/api/uiprefs", "network": True,
                 "text": "[WinError 10061] No connection could be made because the target "
                         "machine actively refused it", "body": ""}
_t = zn.api_fail_text("/api/uiprefs")
if BAD.search(_t):
    fails.append("جملة فشل الاتصال فيها تفاصيل تقنية: %r" % (_t[:120],))
if "مش قادر" not in _t:
    fails.append("جملة فشل الاتصال مش بتقول الحقيقة بعربي: %r" % (_t[:120],))

# ---------------------------------------------------------------- ٥: الشرائح كلمات قصيرة بس
for key, lbl in w.home.chips.items():
    if len((lbl.text() or "").strip()) > 12:
        fails.append("شريحة %s فيها نص طويل (%d حرف): %r" % (key, len(lbl.text()), lbl.text()[:40]))

if fails:
    print("فشل:")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("ناجح: مفيش نص خطأ خام ولا رقم بورت على الشاشة، والشريحة كلمة قصيرة والشرح تحتها")
