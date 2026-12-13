"""A111: تحذير حد الحسابات بيظهر جوه رسالة إضافة الحساب الموجودة، ومش بيمنع الإضافة."""
import os, sys
os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from PySide6.QtWidgets import QApplication
import zaynox_native as zn

app = QApplication.instance() or QApplication(sys.argv[:1])
zn.set_boot_phase(False)
w = zn.MainWindow()
w.apply_theme("نهار Day")
w.resize(900, 620)

WARN = ("تحذير: المزود Custom مسجّل عنده حد أقصى 1 حساب، وعندك دلوقتي 2. "
        "الحساب اتحفظ، بس ممكن المزود يوقف الزيادة. راجع شروطه.")
calls = []


def fake_api(path, payload=None, timeout=5, port=None):
    calls.append(path)
    if path == "/api/account/add":
        return {"id": "acc-2", "message": "اتحفظ والمفتاح اتحقق منه ✓", "note": WARN, "verified": True}
    return {}


def sync_bg(work, done, busy=None, say=None):
    done(work())


zn.api = fake_api
w._bg_run = sync_bg
w.account_add("custom", "حساب تاني", "k2", {})
assert "/api/account/add" in calls, calls
shown = w.models.addMsg.text()
assert "حد أقصى 1 حساب" in shown, shown
assert "تحذير" in shown, shown
assert "اتحفظ والمفتاح اتحقق منه" in shown, "رسالة النجاح لازم تفضل ظاهرة مع التحذير"

# ومن غير تحذير: مفيش كلمة تحذير مخترعة
w.models.addMsg.setText("")


def fake_api_clean(path, payload=None, timeout=5, port=None):
    calls.append(path)
    if path == "/api/account/add":
        return {"id": "acc-3", "message": "اتحفظ والمفتاح اتحقق منه ✓", "note": "", "verified": True}
    return {}


zn.api = fake_api_clean
w.account_add("custom", "حساب تالت", "k3", {})
shown = w.models.addMsg.text()
assert "تحذير" not in shown, ("مفيش تحذير من غير سبب", shown)
w.close()
print("PASS A111")
