"""156: من غير حساب، أول رسالة بتقول سطر واحد إن الرد من مزود عام مجاني.

المراجع شاف إن أول رسالة راحت text.pollinations.ai من غير أي سطر على الشاشة
وقت الإرسال. المطلوب سطر واحد، مرة واحدة، مش بانر ولا إعداد.
"""
import os, sys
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
    w.show()
    w.goto("chat")
    for _ in range(20):
        app.processEvents()
    bad = []

    # من غير حساب: سطر واحد ظاهر، وفيه إن الرسالة بتتبعت للمزود العام
    w._no_accounts = True
    w._pub_disclosed = False
    w._disclose_public_provider()
    first = w.chat.errLine.text()
    print("note:", first[:80])
    if "مزود عام مجاني" not in first or "بتتبعتله" not in first:
        bad.append(("السطر مش بيقول الحقيقة", first))
    if not w.chat.errLine.isVisible():
        bad.append(("السطر مش ظاهر", w.chat.errLine.isHidden(), w.chat.errLine.text()[:40]))
    # مش بيتكرر
    w._disclose_public_provider()
    if w.chat.errLine.text() != first:
        bad.append(("السطر اتكرر أو اتغير", w.chat.errLine.text()))

    # مع حساب: مفيش سطر خالص
    w2 = zn.MainWindow()
    w2.apply_theme("نهار Day")
    w2.show()
    w2.goto("chat")
    for _ in range(20):
        app.processEvents()
    w2._no_accounts = False
    w2._pub_disclosed = False
    w2._disclose_public_provider()
    if w2.chat.errLine.isVisible() and "مزود عام" in w2.chat.errLine.text():
        bad.append(("السطر ظهر ومعاك حساب", w2.chat.errLine.text()))
    w.close()
    w2.close()
    if bad:
        print("FAIL:", bad)
        return 1
    print("OK: سطر واحد مرة واحدة من غير حساب، ومفيش سطر لما يكون فيه حساب")
    return 0


if __name__ == "__main__":
    sys.exit(main())
