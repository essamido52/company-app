"""168: كل إعادة رسم بتسجل وقتها، عشان الفجوة اللي بين الرد والطلب اللي بعده تبان.

المستخدم شاف 92 ثانية بين نهاية رد وبداية الطلب اللي بعده، والمحرك سجل prep=0ms،
فالمطلوب إن الواجهة كمان تسجل وقت الرسم (اللي بيحصل على خيط الواجهة) بنفسها.
"""
import os
import tempfile
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication

LOG = os.path.join(tempfile.gettempdir(), "z168-log-test.txt")


def main():
    app = QApplication(sys.argv[:1])
    zn.set_boot_phase(False)
    zn.LOGPATH = LOG
    try:
        open(LOG, "w").close()
    except Exception:
        pass
    w = zn.MainWindow()
    w.apply_theme("نهار Day")
    w._fetch = lambda proj: {"project": proj}   # مفيش باكند هنا: المقاس هو السجل
    w._apply_refresh = lambda data: None         # الرسم نفسه مش موضوع التست
    w.refresh(sync=True)
    txt = ""
    try:
        txt = open(LOG, encoding="utf-8", errors="replace").read()
    except Exception:
        pass
    print("سطر الرسم:", [l for l in txt.splitlines() if "refresh:" in l][:1])
    if "refresh: fetch=" not in txt or "apply=" not in txt or "fit=" not in txt:
        print("FAIL: إعادة الرسم مش بتسجل وقتها")
        return 1
    # والمسار اللي البرنامج بيشتغل بيه (غير متزامن) بيسجل كمان
    w._on_refresh_data({"project": "p"})
    txt = open(LOG, encoding="utf-8", errors="replace").read()
    if "refresh(ui): apply=" not in txt:
        print("FAIL: مسار الرسم غير المتزامن مش بيسجل")
        return 1
    print("OK: الرسم بيسجل وقته في المسارين")
    w.close()
    return 0


if __name__ == "__main__":
    sys.exit(main())
