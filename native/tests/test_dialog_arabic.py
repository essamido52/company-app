"""أزرار الديالوج الافتراضية عربي.

Qt بيرسم OK/Cancel بالإنجليزي مهما كانت الواجهة، وكان ديالوج «مشروع جديد»
بيطلع بزرارين إنجليزي وسط واجهة عربي. الاختبار بيمسك:
1) QMessageBox بأزرار موافق/إلغاء بيطلع عربي.
2) QMessageBox بأزرار أيوه/لأ/حفظ/تجاهل بيطلع عربي.
3) QInputDialog (زي ديالوج مشروع جديد) أزراره عربي.
4) مفيش زرار افتراضي فاضل بنص إنجليزي.
"""
import importlib.util
import os
import sys
import time

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")

from PySide6.QtWidgets import QApplication, QInputDialog, QMessageBox, QPushButton

app = QApplication.instance() or QApplication(sys.argv[:1])
spec = importlib.util.spec_from_file_location("zaynox_native", SRC)
zn = importlib.util.module_from_spec(spec)
sys.modules["zaynox_native"] = zn
spec.loader.exec_module(zn)

fails = []


def pump(n=8):
    for _ in range(n):
        app.processEvents()
        time.sleep(0.03)


w = zn.MainWindow()
w.show()
pump()

# 1) موافق/إلغاء
mb = QMessageBox(QMessageBox.Warning, "مشروع جديد", "فشل إنشاء المشروع: تجربة",
                 QMessageBox.Ok | QMessageBox.Cancel)
mb.show()
pump()
texts = [b.text() for b in mb.buttons()]
if sorted(texts) != sorted(["موافق", "إلغاء"]):
    fails.append("QMessageBox موافق/إلغاء: %r" % (texts,))
mb.close()

# 2) أيوه/لأ/حفظ/تجاهل
mb2 = QMessageBox(QMessageBox.Question, "تأكيد", "هتحذف المشروع؟",
                  QMessageBox.Yes | QMessageBox.No | QMessageBox.Save | QMessageBox.Discard)
mb2.show()
pump()
texts2 = [b.text() for b in mb2.buttons()]
for want in ("أيوه", "لأ", "حفظ", "تجاهل"):
    if want not in texts2:
        fails.append("QMessageBox ناقص %s: %r" % (want, texts2))
mb2.close()

# 3) ديالوج مشروع جديد (QInputDialog) — نفس اللي المستخدم شافه بالإنجليزي
dlg = QInputDialog(w)
dlg.setWindowTitle("مشروع جديد")
dlg.setLabelText("اسم المشروع:")
dlg.show()
pump()
dtexts = [b.text() for b in dlg.findChildren(QPushButton) if b.isVisible()]
if sorted(dtexts) != sorted(["موافق", "إلغاء"]):
    fails.append("QInputDialog: %r" % (dtexts,))
dlg.close()

# 4) مفيش نص إنجليزي افتراضي فاضل
for name, tlist in (("messagebox", texts), ("messagebox2", texts2), ("inputdialog", dtexts)):
    for t in tlist:
        if t.strip().lower() in ("ok", "cancel", "yes", "no", "save", "discard", "close", "apply"):
            fails.append("%s فيها نص إنجليزي: %r" % (name, t))

if fails:
    print("FAIL: " + " | ".join(fails))
    sys.exit(1)
print("ok: أزرار الديالوج كلها عربي (موافق/إلغاء/أيوه/لأ/حفظ/تجاهل)")
