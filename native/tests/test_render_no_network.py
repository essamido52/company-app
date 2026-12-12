"""170: الرسم مابيعملش أي نداء سيرفر على خيط الواجهة.

على ويندوز كانت النافذة بتتجمد 82 ثانية بعد الإرسال: الرد وصل في 252 مللي، وأول
رسم بعد الإرسال جه بعد 82 ثانية. السبب إن _apply_refresh كان بينادي السيرفر 40 مرة
على خيط الواجهة (منهم فحص التحديث اللي بينزل على النت). النداءات بقت في _fetch على
خيط الشغل، والتست ده بيمنع رجوعها.
"""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication


def main():
    app = QApplication(sys.argv[:1])
    zn.set_boot_phase(False)
    w = zn.MainWindow()
    w.apply_theme("نهار Day")
    w.current_project = "p1"
    calls = []

    def spy(path, payload=None, timeout=5, port=None):
        calls.append(path)
        return {}

    real_api = zn.api
    zn.api = spy
    try:
        data = {"v": {"version": "0"}, "projects": [], "msgs": [], "spec": {}, "ledger": [],
                "status": {}, "core_rules": {}, "proj_rules": {}, "mkt_stats": None,
                "mkt_seo": None, "errs": None, "lessons": [], "store_stats": {},
                "store_list": [], "upd": {}, "selfcheck": {}, "linux": {}, "owner": {},
                "friends": [], "ops": {}, "run_state": {}, "run_events": [], "run_files": [],
                "usage_today": {}, "cooldowns": {}, "routing": {}, "insights": {},
                "decisions": {}, "project": "p1", "_pre": {}}
        w._apply_refresh(data)
        app.processEvents()
    finally:
        zn.api = real_api
    print("نداءات سيرفر على خيط الواجهة وقت الرسم:", len(calls))
    if calls:
        print("FAIL: الرسم لسه بينادي السيرفر:", calls[:5])
        return 1
    print("OK: الرسم مابيعملش أي نداء سيرفر")
    w.close()
    return 0


if __name__ == "__main__":
    sys.exit(main())
