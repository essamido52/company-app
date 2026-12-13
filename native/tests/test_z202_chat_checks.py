"""202 (بند 47 و122): فحص المصادر وكشف الهلوسة من جوه الشات.

قبل كده كانوا أدوات مدفونة في العدّة. دلوقتي زرارين جوه الشات بيفحصوا آخر رد
وبيعرضوا النتيجة في سطر تحته، والرد نفسه هو اللي بيتبعت للسيرفر.
"""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication

SENT = []
SRC_REPLY = {"ok": True,
             "sources": [{"url": "https://example.com/a", "ok": True, "title": "A"},
                         {"url": "https://example.com/b", "ok": False}],
             "counts": {"link": 3, "project": 1, "model": 2}}
HALL_REPLY = {"ok": True, "checked": 4, "found": 3, "missing": 1,
              "claims": [{"text": "main.go", "ok": True}, {"text": "ghost.go", "ok": False}]}


def fake_api(path, payload=None, *a, **k):
    SENT.append((path, dict(payload or {})))
    if path.startswith("/api/sources/check"):
        return SRC_REPLY
    if path.startswith("/api/check/halluc"):
        return HALL_REPLY
    return {}


def check_text(chat):
    return str(getattr(chat, "_last_check", "")).replace("\n", " | ")


def main():
    app = QApplication(sys.argv[:1])
    zn.api = fake_api
    w = zn.MainWindow()
    w.resize(900, 620)
    w.show()
    app.processEvents()
    chat = w.chat

    # 1) شات فاضي: مفيش أزرار فحص ومفيش رد
    chat.render([], True)
    app.processEvents()
    assert chat.srcBtn.isHidden() and chat.hallBtn.isHidden(), "أزرار الفحص ظاهرة في شات فاضي"
    chat._check_reply("sources")
    app.processEvents()
    assert "مفيش رد" in check_text(chat), check_text(chat)

    # 2) فيه رد: الزرارين ظاهرين، وفحص المصادر بيبعت نص الرد وبيعرض الأرقام
    msgs = [{"role": "user", "text": "الرابط ده صح؟"},
            {"role": "assistant", "text": "أيوه، شوف https://example.com/a و https://example.com/b"}]
    chat.render(msgs, True)
    app.processEvents()
    assert not chat.srcBtn.isHidden() and not chat.hallBtn.isHidden(), "أزرار الفحص مش ظاهرة مع وجود رد"
    chat.srcBtn.click()
    app.processEvents()
    txt = check_text(chat)
    assert "1 لينك بيفتح" in txt and "1 مش بيفتح" in txt, txt
    assert "3 لينك" in txt and "1 ملف في المشروع" in txt and "2 دماغ الموديل" in txt, txt
    assert SENT and SENT[-1][0].startswith("/api/sources/check"), SENT[-1][0]
    assert "example.com/b" in SENT[-1][1].get("text", ""), SENT[-1][1]
    print("sources ->", txt.replace("\n", " | ")[:160])

    # 3) كشف الهلوسة: الأرقام والادعاءات الناقصة
    chat.hallBtn.click()
    app.processEvents()
    txt = check_text(chat)
    assert "فحصت 4 ادعاء" in txt and "3 موجود" in txt and "1 مش موجود" in txt, txt
    assert "ghost.go" in txt, txt
    print("halluc ->", txt.replace("\n", " | ")[:160])
    print("OK")


main()
