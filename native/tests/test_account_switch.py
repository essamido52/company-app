"""تفعيل/تبديل الحسابات في صفحة الموديلات.

الاختبار بيمسك:
1) كل حساب له زرار بيقول حالته الحقيقية: «وقّفه» لو شغال، «شغّله» لو متوقف.
2) الزرار بينادي على المسار الصح بالـid الصح.
3) مزود عنده حسابات له زرار تبديل، ونصه بيتبع الحالة الحقيقية.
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
w = zn.MainWindow()
w.resize(1200, 800)

calls = []
w.models.on_toggle = lambda i: calls.append(("toggle", i))
w.models.on_rotate = lambda i: calls.append(("rotate", i))

data = {"providers": [{"id": "openrouter", "name": "OpenRouter", "rotate_accounts": False}],
        "accounts": [{"ID": "a1", "Label": "حساب أول", "Provider": "openrouter", "KeyMask": "sk-…1", "Enabled": True},
                     {"ID": "a2", "Label": "حساب تاني", "Provider": "openrouter", "KeyMask": "sk-…2", "Enabled": False}]}
w.models.render(data, {})
app.processEvents()
btns = w.models.findChildren(QPushButton)
labels = [b.text() for b in btns]
if "وقّفه" not in labels:
    fails.append("الحساب الشغال مالوش زرار «وقّفه»: %r" % labels)
if "شغّله" not in labels:
    fails.append("الحساب المتوقف مالوش زرار «شغّله»: %r" % labels)
if "التبديل مقفول" not in labels:
    fails.append("مفيش زرار تبديل للمزود: %r" % labels)

for b in btns:
    if b.text() == "وقّفه":
        b.click()
    elif b.text() == "شغّله":
        b.click()
    elif b.text() == "التبديل مقفول":
        b.click()
app.processEvents()
if ("toggle", "a1") not in calls or ("toggle", "a2") not in calls:
    fails.append("زرار التفعيل مش بينادي بالـid الصح: %r" % calls)
if ("rotate", "openrouter") not in calls:
    fails.append("زرار التبديل مش بينادي على المزود الصح: %r" % calls)

# الحالة الحقيقية: لما التبديل يبقى مفتوح، النص بيقول كده
data["providers"][0]["rotate_accounts"] = True
w.models.render(data, {})
app.processEvents()
if "بيبدّل بين الحسابات" not in [b.text() for b in w.models.findChildren(QPushButton)]:
    fails.append("نص زرار التبديل مش بيتبع الحالة الحقيقية")

if fails:
    print("FAIL")
    for f in fails:
        print("  -", f)
    sys.exit(1)
print("ok: تفعيل الحساب وتبديله بنص حالة حقيقي ونداء صح")
