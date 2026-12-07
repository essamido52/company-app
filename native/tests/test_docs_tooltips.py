"""صفحة التوثيق لازم يبقى فيها tooltips على العناصر اللي المستخدم بيتفاعل معاها.

الفحص T/docs كان بيقول مفيش أي tooltip في الصفحة كلها.
"""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, HERE)

import zaynox_native as zn  # noqa: E402
from PySide6.QtWidgets import QApplication, QLabel  # noqa: E402

app = QApplication.instance() or QApplication(sys.argv[:1])
fails = []

docs = {
    "count": 2,
    "groups": [{
        "name": "المشروع",
        "entries": [
            {"name": "ابدأ مشروع", "method": "POST", "endpoint": "/api/projects/new",
             "what": "بيعمل مشروع جديد باسم", "state": "متوصلة",
             "example": "curl -X POST /api/projects/new", "tip": "الاسم لازم يكون لاتيني"},
            {"name": "صدّر الحزمة", "method": "GET", "endpoint": "/api/project/export-package",
             "what": "بيطلع ملف فيه المشروع كله", "state": "متوصلة"},
        ],
    }],
}

page = zn.DocsPage()
page.resize(1044, 740)
page.show()
app.processEvents()
page.render(docs)
app.processEvents()

tips = [l.toolTip() for l in page.findChildren(QLabel) if l.toolTip().strip()]
if not tips:
    fails.append("مفيش أي tooltip في صفحة التوثيق")
if not any("الأمر" in t for t in tips):
    fails.append("مفيش tooltip على سطر الأمر: %r" % tips[:4])
if not any("الميزة" in t for t in tips):
    fails.append("مفيش tooltip على اسم الميزة: %r" % tips[:4])

if fails:
    print("FAIL")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("PASS")
