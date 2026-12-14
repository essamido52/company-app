"""171: أول رسم في جلسة جديدة كان بياخد 83 ثانية على ويندوز، ومحدش عارف أنهي صفحة.

التست ده بيتأكد إن كل صفحة بتسجل وقت رسمها لما يعدي 250 مللي، وإن سطر التجميد
بيقوا بيقول إيه اللي كان شغال وقتها.
"""
import os
import tempfile
import sys
import time

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication

LOG = os.path.join(tempfile.gettempdir(), "z171-log.txt")


def main():
    app = QApplication(sys.argv[:1])
    zn.set_boot_phase(False)
    zn.LOGPATH = LOG
    open(LOG, "w").close()
    w = zn.MainWindow()
    w.apply_theme("نهار Day")
    # صفحة بطيئة زي أول بناء للودجتس على ويندوز
    slow = w.pages.get("models")
    if slow is None:
        print("FAIL: مفيش صفحة موديلات")
        return 1
    real = slow.render
    slow.render = lambda *a, **k: (time.sleep(0.3), real(*a, **k))
    w._install_render_timing()   # التوقيت بيتحط على النسخة الحالية
    data = {"v": {"version": "0"}, "projects": [], "msgs": [], "spec": {}, "ledger": [],
            "status": {}, "core_rules": {}, "proj_rules": {}, "mkt_stats": None,
            "mkt_seo": None, "errs": None, "lessons": [], "store_stats": {},
            "store_list": [], "upd": {}, "selfcheck": {}, "linux": {}, "owner": {},
            "friends": [], "ops": {}, "run_state": {}, "run_events": [], "run_files": [],
            "usage_today": {}, "cooldowns": {}, "routing": {}, "insights": {},
            "decisions": {}, "project": "p1", "_pre": {}}
    w._apply_refresh(data)
    app.processEvents()
    txt = open(LOG, encoding="utf-8", errors="replace").read()
    slow_lines = [l for l in txt.splitlines() if "render slow:" in l]
    print("سطور الرسم البطيء:", slow_lines[:2])
    if not any("models" in l for l in slow_lines):
        print("FAIL: الصفحة البطيئة ماتسجلتش بالاسم")
        return 1
    # سطر التجميد بيقول إيه اللي كان شغال
    zn.CURRENT_STEP = "رسم models"
    w._ui_beat = time.monotonic() - 2.0
    w._on_ui_beat()
    txt = open(LOG, encoding="utf-8", errors="replace").read()
    fz = [l for l in txt.splitlines() if "ui freeze:" in l]
    print("سطر التجميد:", fz[:1])
    if not fz or "رسم models" not in fz[-1]:
        print("FAIL: سطر التجميد مش بيقول الخطوة")
        return 1
    print("OK: الرسم البطيء والتجميد بيتسجلوا بالاسم")
    w.close()
    return 0


if __name__ == "__main__":
    sys.exit(main())
