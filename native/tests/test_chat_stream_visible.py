"""z128: طول نص صفحة الشات بيزيد مع كل جزء نازل — زي ما الأوديت بيقيسه بالظبط."""
import os
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")

from PySide6.QtWidgets import QApplication, QLabel  # noqa: E402

app = QApplication.instance() or QApplication([])

import zaynox_native as z  # noqa: E402


def page_len(page):
    return sum(len(w.text() or "") for w in page.findChildren(QLabel))


def pump(ms):
    end = time.monotonic() + ms / 1000.0
    while time.monotonic() < end:
        app.processEvents()
        time.sleep(0.01)


chat = z.ChatPage()
chat.resize(700, 700)
chat.show()
pump(50)

chat.stream_begin()
first = page_len(chat)
lens = [first]
for i in range(10):
    chat.stream_add("جزء رقم %d من الرد. " % (i + 1))
    pump(200)
    lens.append(page_len(chat))
chat.stream_end()
pump(120)
after = page_len(chat)

increases = sum(1 for a, b in zip(lens, lens[1:]) if b > a)
print("أطوال نص الشات بالترتيب:", lens, "بعد النهاية:", after)
assert increases >= 5, "الطول زاد %d مرات بس، لازم 5 على الأقل: %s" % (increases, lens)
assert after >= lens[-1], "الفقاعة نقصت بعد النهاية: %d < %d" % (after, lens[-1])
print("PASS")
