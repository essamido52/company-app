"""اسم المشروع: العربي مسموح، والرفض بس للي بيكسر اسم الفولدر.

كان الشرط القديم إنجليزي/أرقام/-/_ بس، فاسم عربي كان بيترفض في ديالوج
«مشروع جديد» رغم إن محمد بيتكلم عربي. التست بيمسك:
1) أسماء عربية وإنجليزية عادية بتعدي.
2) الفواصل والأسماء المحجوزة والنقطة/المسافة في الآخر بتترفض برسالة عربية.
3) الترميز: اسم عربي في الاستعلام بيتحوّل %hex قبل ما الطلب يطلع، وإلا urllib
   بيرمي UnicodeEncodeError وكل نداء على المشروع يفشل.
"""
import importlib.util
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")

from PySide6.QtWidgets import QApplication

app = QApplication.instance() or QApplication(sys.argv[:1])
spec = importlib.util.spec_from_file_location("zaynox_native", SRC)
zn = importlib.util.module_from_spec(spec)
sys.modules["zaynox_native"] = zn
spec.loader.exec_module(zn)

fails = []

good = ["متجر الأدوات", "متجر", "my-project", "my_project", "My Project 2",
        "v1.2", "مشروع 2026", "متجر-الأدوات_2"]
for n in good:
    why = zn.project_name_error(n)
    if why:
        fails.append("اسم مفروض ينفع اترفض %r: %s" % (n, why))

bad = ["", "   ", "a/b", "a\\b", "a:b", "a*b", "a?b", 'a"b', "a<b", "a>b", "a|b",
       "اسم.", "CON", "con", "NUL", "COM1", "LPT9", "con.txt", "ا" * 65]
for n in bad:
    if not zn.project_name_error(n):
        fails.append("اسم مفروض يترفض اتقبل %r" % (n,))

# المسافة في الآخر بتتشال قبل الحفظ، فالفولدر عمره ما يخلص بمسافة
if zn.project_name_error("اسم ") != "":
    fails.append("مسافة في الآخر اترفضت بدل ما تتشال")
if zn.project_name_error("اسم.") == "":
    fails.append("نقطة في الآخر اتقبلت")

# الرسالة نفسها لازم تكون عربي ومتقولش شرط إنجليزي
why = zn.project_name_error("a/b")
if why and ("english" in why.lower() or "إنجليزي" in why and "ممنوع" not in why):
    fails.append("رسالة الرفض بتتكلم عن شرط إنجليزي: %s" % why)

# الترميز: العربي بيتحوّل، والمسافة بتتحوّل، والبنية بتفضل زي ما هي
u = zn.safe_url("http://127.0.0.1:8787/api/chat/history?project=متجر الأدوات")
if "متجر" in u or " " in u:
    fails.append("الرابط لسه فيه عربي أو مسافة: %s" % u)
if not u.startswith("http://127.0.0.1:8787/api/chat/history?project="):
    fails.append("بنية الرابط اتكسرت: %s" % u)
if "%D9%85" not in u.upper():
    fails.append("العربي ماتحولش %hex: %s" % u)

if fails:
    print("FAIL: " + " | ".join(fails))
    sys.exit(1)
print("ok: العربي مسموح في اسم المشروع، والمرفوض بيترفض، والرابط بيترمز")
