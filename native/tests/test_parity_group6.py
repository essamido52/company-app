"""196 (webhook عند الانتهاء) و186 (نسخة على فلاشة) — من كروت الإعدادات."""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, HERE)

import zaynox_native as zn  # noqa: E402
from PySide6.QtWidgets import QApplication  # noqa: E402

app = QApplication.instance() or QApplication(sys.argv[:1])
fails = []
calls = []
replies = {}
zn.LAST_ERROR = {"status": 0, "text": ""}


def fake_api(path, payload=None, *a, **k):
    calls.append((path, payload))
    key = path.split("?")[0]
    if callable(replies.get(key)):
        return replies[key](payload)
    return replies.get(key)


zn.api = fake_api
w = zn.MainWindow()
w.resize(1044, 720)
w.show()
w.apply_theme("نهار Day")
for _ in range(6):
    app.processEvents()
sett = w.sett

# --- 196: webhook -----------------------------------------------------------
sett.render_hook({"url": "https://example.com/hook", "note": "بيبعت POST بالمشروع والحدث والوقت"})
if sett.hookIn.text() != "https://example.com/hook":
    fails.append("196: الرابط المحفوظ مش معروض في الخانة")
replies["/api/webhook/done"] = {"ok": True, "url": "https://new.example/h", "note": "ملاحظة السيرفر"}
sett.hookIn.setText("https://new.example/h")
sett.hookBtn.click()
sent = [c for c in calls if c[0] == "/api/webhook/done" and isinstance(c[1], dict)]
if not sent or sent[-1][1].get("url") != "https://new.example/h":
    fails.append("196: الحفظ مابعتش الرابط الصح")
if sett.hookIn.text() != "https://new.example/h" or "ملاحظة السيرفر" not in sett.hookNote.text():
    fails.append("196: بعد الحفظ الخانة والملاحظة مش من رد السيرفر")
# رابط مرفوض: الخانة ترجع للمحفوظ والرسالة من السيرفر
zn.LAST_ERROR = {"status": 400, "text": "الرابط لازم يبدأ بـ http:// أو https://"}
replies["/api/webhook/done"] = lambda p=None: ({"ok": True, "url": "https://new.example/h"} if p is None
                                              else {"ok": False})
sett.hookIn.setText("ftp://bad")
sett.hookBtn.click()
for _ in range(3):
    app.processEvents()
if sett.hookIn.text() != "https://new.example/h":
    fails.append("196: الخانة فضلت على قيمة مرفوضة (%r)" % sett.hookIn.text())
if "آخر محاولة اترفضت" not in sett.hookNote.text() or "المحفوظ زي ما هو" not in sett.hookNote.text():
    fails.append("196: رسالة الرفض مش بتقول إن المحاولة الأخيرة هي اللي اترفضت")

# --- 186: نسخة على فلاشة ----------------------------------------------------
replies["/api/backup/drive"] = {"ok": "النسخة اتحفظت على الفلاشة: /tmp/x/z.zip", "file": "/tmp/x/z.zip", "files": 17}
sett.driveIn.setText("/tmp/x")
sett.driveBtn.click()
sent = [c for c in calls if c[0] == "/api/backup/drive"]
if not sent or (sent[-1][1] or {}).get("path") != "/tmp/x":
    fails.append("186: الطلب مابعتش مسار الفلاشة")
if "17" not in sett.driveNote.text():
    fails.append("186: نتيجة النسخة مش معروضة")
if "النسخة اتحفظت في: /tmp/x/z.zip" not in sett.driveNote.text():
    fails.append("186: الرسالة لازم تقول المسار اللي حصل فعلًا (%r)" % sett.driveNote.text())
if "الفلاشة" in sett.driveNote.text():
    fails.append("186: ممنوع نقول «فلاشة» على مسار ممكن يكون فولدر عادي")
# مسار فاضي: مفيش نداء
before = len(calls)
sett.driveIn.setText("  ")
sett.driveBtn.click()
if len(calls) != before:
    fails.append("186: مسار فاضي المفروض مايبعتش طلب")

w.close()
if fails:
    print("FAIL")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("PASS")
