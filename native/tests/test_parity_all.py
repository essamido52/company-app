"""تغطية التكافؤ كله في ملف واحد: 24 بند من خريطة النافذة.

كل بند ليه علامة مطلوبة في zaynox_native.py (مسار السيرفر أو اسم العنصر اللي
اتبنى). لو بند اتشال أو اتغيّر اسمه، التست بيفشل ويقول البند.
"""
import os
import sys

HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SRC = os.path.join(HERE, "zaynox_native.py")

# البند: (الوصف، [نصوص لازم تكون موجودة])
ITEMS = [
    ("81", "وضع الوصول", ["/api/access/mode", "/api/access/paths", "onAccessMode"]),
    ("194", "حجم ومكان النافذة", ["/api/uiprefs", "_restore_geom"]),
    ("198", "آخر مشروع", ["/api/lastproject", "_remember_project"]),
    ("185", "بحث في قايمة المزودين", ["/api/accounts/meta", "قايمة المزودين"]),
    ("179", "وسوم الحساب", ["/api/accounts/meta/set", "وسوم"]),
    ("180", "لون وملاحظة الحساب", ["/api/accounts/meta/set", "color"]),
    ("195", "تفعيل/تعطيل جماعي", ["/api/accounts/toggle-bulk"]),
    ("105", "تخمين شكل المفتاح", ["guess-provider"]),
    ("191", "سجل الاستخدام", ["/api/usage/history"]),
    ("158", "استيراد فولدر", ["/api/projects/import-folder"]),
    ("181", "نسخة من مشروع", ["/api/project/clone"]),
    ("156", "مقارنة تشغيلين", ["/api/runs/compare"]),
    ("160", "أفكار مشاريع", ["/api/ideas"]),
    ("167", "الإنتاجية", ["/api/d/productivity"]),
    ("145", "تقدير التكلفة", ["/api/d/cost-estimate"]),
    ("159", "كانبان الخطة", ["/api/plan"]),
    ("141", "فرع محادثة", ["/api/chat/branch", "/api/chat/history"]),
    ("144", "الكلام (TTS)", ["/api/tts", "on_speak"]),
    ("152", "إعادة المحاولة بتوضيح", ["/api/plan/retry"]),
    ("169", "لوحة الاختصارات", ["/api/d/shortcuts"]),
    ("150", "وضع الشرح المبسّط", ["/api/simple-mode", "on_simple"]),
    ("196", "webhook عند الانتهاء", ["/api/webhook/done", "on_hook"]),
    ("186", "نسخة احتياطية", ["/api/backup/drive", "on_backup"]),
    ("149", "وقت الفراغ", ["/api/idle/config", "/api/idle/batches", "/api/idle/propose",
                          "/api/idle/approve", "/api/idle/reject", "/api/idle/undo",
                          "وقت الفراغ", "on_idle_save", "on_idle_do"]),
]

fails = []
with open(SRC, encoding="utf-8") as fh:
    code = fh.read()

for num, desc, needles in ITEMS:
    for nd in needles:
        if nd not in code:
            fails.append("بند %s (%s): النص المطلوب مش موجود في النافذة: %r" % (num, desc, nd))

# النافذة لازم تفضل قايمة على الويب: ملف واجهة الويب مكانه (لو الشجرة كاملة)
web = os.path.join(os.path.dirname(HERE), "src", "app", "ui", "index.html")
if os.path.exists(os.path.dirname(os.path.dirname(web))):
    if not os.path.exists(web):
        fails.append("واجهة الويب اتشالت من الشجرة قبل ما التكافؤ يتأكد")

# وممنوع أي مسار endpoint أو رقم حالة HTTP في نص بيوصل للمستخدم
# (اسم الميثود زي POST مش مسار ولا رقم، فمش داخل في الممنوع)
import re  # noqa: E402
for m in re.finditer(r'(?:QLabel|QCheckBox|QPushButton|setText|setToolTip)\(\s*"([^"]*)"', code):
    t = m.group(1)
    if "/api/" in t or "/chat" in t or re.search(r'(?<![\d.])[45]\d\d(?![\d.])', t):
        fails.append("نص للمستخدم فيه مسار endpoint أو رقم HTTP: %r" % t)

print("FAILS: %d" % len(fails))
for f in fails:
    print(" - " + f)
sys.exit(1 if fails else 0)
