"""A118: تنبيه تدهور المزود بيظهر في صفحة التشغيل من بيانات /api/insights الحقيقية.

الكشف نفسه (لوج حقيقي فيه فشل متكرر -> degradation) متغطي في Go:
TestInsightsFromRealLogs. هنا بنتأكد إن اللي السيرفر بيرجّعه بيترسم للمستخدم.
"""
import os, sys
os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from PySide6.QtWidgets import QApplication, QLabel
import zaynox_native as zn

app = QApplication.instance() or QApplication(sys.argv[:1])
zn.set_boot_phase(False)
w = zn.MainWindow()
w.apply_theme("نهار Day")
w.resize(900, 620)

NOTE = "المزود Custom بيرجع أخطاء في 5 من آخر 6 طلبات — جرب مزود تاني"
w.ops.render([], "", {}, [], [], {}, {"degradation": [{"provider": "custom", "note": NOTE}]}, {})
texts = [lb.text() for lb in w.ops.findChildren(QLabel)]
hit = [t for t in texts if t.startswith("⚠") and NOTE in t]
assert hit, ("تنبيه التدهور مش ظاهر", [t for t in texts if "⚠" in t][:3])

# من غير تدهور: مفيش تنبيه مخترع
w.ops.render([], "", {}, [], [], {}, {"degradation": []}, {})
texts2 = [lb.text() for lb in w.ops.findChildren(QLabel)]
assert not [t for t in texts2 if t.startswith("⚠")], [t for t in texts2 if t.startswith("⚠")][:3]
w.close()
print("PASS A118")
