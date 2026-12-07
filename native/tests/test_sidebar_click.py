"""الضغط على عنوان المجموعة بيفتحها ويقفلها.

كان العيب: الزرار checkable فبيقلب isChecked قبل ما إشارة clicked توصل، وكود
التبديل كان بيقلبها تاني، فالنتيجة إن المجموعة تفضل مقفولة على طول — يعني
«الموديلات» و«التشغيل» مش موجودين لمستخدم جديد أصلاً.

الاختبار بيمسك:
1) دوسة على عنوان المجموعة بتفتحها وبتوري أقسامها.
2) دوسة تانية بتقفلها.
3) فتح مجموعة مش بيقفل التانية.
4) على حساب فاضي «الإدارة» مفتوحة لوحدها عشان «الموديلات» تبان.
"""
import importlib.util
import os
import sys
import time

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")

from PySide6.QtWidgets import QApplication, QWidget, QVBoxLayout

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


host = QWidget()
host.resize(900, 620)
lay = QVBoxLayout(host)
lay.setContentsMargins(0, 0, 0, 0)
sb = zn.Sidebar(lambda k: None, lambda n: None)
lay.addWidget(sb)
host.show()
pump()

# 1) دوسة بتفتح
sb.groups["الإدارة"]["head"].click()
pump()
if "الإدارة" not in sb.open_groups():
    fails.append("دوسة على «الإدارة» مفتحتهاش")
if not sb.nav["models"].isVisible():
    fails.append("«الموديلات» مش ظاهرة بعد فتح «الإدارة»")

# 2) دوسة تانية بتقفل
sb.groups["الإدارة"]["head"].click()
pump()
if "الإدارة" in sb.open_groups():
    fails.append("دوسة تانية مقفلتش «الإدارة»")
if sb.nav["models"].isVisible():
    fails.append("«الموديلات» لسه ظاهرة بعد قفل «الإدارة»")

# 3) فتح مجموعة مش بيقفل التانية
sb.groups["الإدارة"]["head"].click()
pump()
sb.groups["المشروع"]["head"].click()
pump()
opened = sb.open_groups()
for want in ("الإدارة", "المشروع"):
    if want not in opened:
        fails.append("فتح «المشروع» قفل «%s» (المفتوح: %r)" % (want, opened))
if not (sb.nav["models"].isVisible() and sb.nav["spec"].isVisible()):
    fails.append("أقسام المجموعتين مش ظاهرة مع بعض")

# 4) حساب فاضي: «الإدارة» مفتوحة لوحدها
sb2 = zn.Sidebar(lambda k: None, lambda n: None)
sb2.show()
pump()
sb2.open_admin_if_empty(True)
pump()
if "الإدارة" not in sb2.open_groups():
    fails.append("حساب فاضي: «الإدارة» مش مفتوحة")
if not sb2.nav["models"].isVisible():
    fails.append("حساب فاضي: «الموديلات» مش ظاهرة")

if fails:
    print("FAIL: " + " | ".join(fails))
    sys.exit(1)
print("ok: عنوان المجموعة بيفتح ويقفل، والمجموعات مستقلة، والإدارة مفتوحة على حساب فاضي")
