"""z273: الرد المقطوع بيبان مقطوع في الواجهة، مش كأنه كامل.

قبل كده أي رد كان بيتعرض كأن الموديل خلص كلامه، حتى لو المزود قال إنه وقف
عند سقف التوكنز. المطلوب هنا 3 حاجات:
1) رسالة متخزنة بعلامة قطع: يظهر تحتها سطر واضح فيه «ناقص»، وده لابل لوحده.
2) رسالة كاملة: مفيش أي سطر زيادة تحتها.
3) الرد المتدفق: السيرفر بيبعت سبب القطع في حدث النهاية، والواجهة لازم تنقله
   من غير ما ترميه (بنحقن رد SSE وهمي، مفيش شبكة).
"""
import io
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication, QLabel

fails = []


def check(cond, msg):
    if not cond:
        fails.append(msg)


def labels_of(box):
    """كل QLabel جوه الصندوق بالترتيب، سواء مباشر أو جوه صف."""
    out = []
    for i in range(box.count()):
        w = box.itemAt(i).widget()
        if w is None:
            continue
        if isinstance(w, QLabel):
            out.append(w)
            continue
        out.extend(w.findChildren(QLabel))
    return out


class FakeResp(object):
    """رد SSE وهمي: نفس شكل اللي _stream_send بيقراه."""

    def __init__(self, lines):
        self._lines = lines
        self.headers = {}

    def __enter__(self):
        return self

    def __exit__(self, *a):
        return False

    def __iter__(self):
        for ln in self._lines:
            yield (ln + "\n").encode("utf-8")


def main():
    app = QApplication(sys.argv[:1])
    zn.set_boot_phase(False)
    w = zn.MainWindow()

    # 1) رسالة مقطوعة متخزنة: سطر واضح تحت الفقاعة
    msgs = [
        {"id": 1, "who": "user", "text": "اشرح الخطة", "ts": "2026-12-17T03:00:00Z"},
        {"id": 2, "who": "company", "text": "أول نقطة في الخطة", "ts": "2026-12-17T03:00:05Z",
         "truncated": True, "trunc_reason": "length",
         "trunc_note": "الرد ناقص — الموديل وقف عند سقف التوكنز (max_tokens)، والباقي ماجاش."},
    ]
    w.chat.render(msgs, True)
    labs = labels_of(w.chat.msgLay)
    notes = [l for l in labs if l.property("znTrunc")]
    check(len(notes) == 1, "المفروض سطر قطع واحد للرسالة المقطوعة، لقيت %d" % len(notes))
    if notes:
        txt = notes[0].text()
        check("ناقص" in txt, "سطر القطع مش بيقول إن الرد ناقص: %r" % txt)
        check("⚠" in txt, "سطر القطع مش واضح (مفيش علامة): %r" % txt)
        check(notes[0].wordWrap(), "سطر القطع مش ملتف، النص الطويل هيتقص")
        check(notes[0].minimumWidth() >= 240, "سطر القطع ضيق أوي: %d" % notes[0].minimumWidth())
    # النص نفسه مش متلزق فيه العلامة
    texts = [l.text() for l in labs]
    check("أول نقطة في الخطة" in texts, "نص الرد المقطوع نفسه مش معروض")
    check(not any(("ناقص" in t and l.property("znTrunc") is not True) for t, l in zip(texts, labs)),
          "العلامة اتلزقت في نص الرد بدل سطر لوحده")

    # 2) رسالة كاملة: مفيش سطر قطع
    w.chat.render([{"id": 3, "who": "company", "text": "الخطة كاملة", "ts": "2026-12-17T03:01:00Z"}], True)
    labs2 = labels_of(w.chat.msgLay)
    check(not [l for l in labs2 if l.property("znTrunc")], "رد كامل طلع تحته سطر قطع")
    check(any("الخطة كاملة" in l.text() for l in labs2), "الرد الكامل مش معروض")

    # 3) الرد المتدفق: سبب القطع بيوصل من حدث النهاية
    lines = [
        'data: {"choices":[{"delta":{"content":"أول نقطة"}}]}',
        'data: {"reply":"أول نقطة","truncated":true,"truncated_reason":"length",'
        '"truncated_note":"الرد ناقص — الموديل وقف عند سقف التوكنز (max_tokens)، والباقي ماجاش."}',
    ]
    real = zn.urllib.request.urlopen
    zn.urllib.request.urlopen = lambda *a, **k: FakeResp(lines)
    try:
        r = w._stream_send("z273probe", "اشرح الخطة")
    finally:
        zn.urllib.request.urlopen = real
    check(isinstance(r, dict), "الستريم مارجّعش نتيجة: %r" % (r,))
    if isinstance(r, dict):
        check(r.get("reply") == "أول نقطة", "نص الرد المتدفق غلط: %r" % (r.get("reply"),))
        check("ناقص" in str(r.get("truncated_note") or ""),
              "سبب القطع ضاع في الطريق من السيرفر للواجهة: %r" % (r,))

    if fails:
        for f in fails:
            print("FAIL:", f)
        sys.exit(1)
    print("z273 ok: 3/3")


main()
