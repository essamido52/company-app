"""D03: الشات بيستقبل الرد على أجزاء قبل ما يخلص، ولو المسار مش متاح بيرجع للمسار العادي."""
import importlib.util
import io
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "zaynox_native.py")

from PySide6.QtWidgets import QApplication

app = QApplication.instance() or QApplication(sys.argv[:1])
spec = importlib.util.spec_from_file_location("zaynox_native", SRC)
zn = importlib.util.module_from_spec(spec)
sys.modules["zaynox_native"] = zn
spec.loader.exec_module(zn)

fails = []

CHUNKS = [
    b'data: {"choices":[{"delta":{"content":"\xd8\xa3\xd9\x88\xd9\x84 "}}]}\n',
    b'data: {"choices":[{"delta":{"content":"\xd8\xac\xd8\xb2\xd8\xa1 "}}]}\n',
    b'data: {"choices":[{"delta":{"content":"\xd9\x85\xd9\x86 \xd8\xa7\xd9\x84\xd8\xb1\xd8\xaf"}}]}\n',
    b"data: [DONE]\n",
    b'event: done\ndata: {"reply":"x"}\n',
]


class FakeResp(io.BytesIO):
    def __enter__(self):
        return self

    def __exit__(self, *a):
        return False


seen = []


def fake_urlopen(req, timeout=None):
    seen.append(req.full_url)
    return FakeResp(b"".join(CHUNKS))


w = zn.MainWindow()
zn.urllib.request.urlopen = fake_urlopen
r = w._stream_send("p1", "اعمل حاجة")
app.processEvents()

if not seen or "/api/chat/stream" not in seen[0]:
    fails.append("النداء مش رايح لمسار الستريمنج: %r" % (seen[:1],))
if not r or "أول" not in str(r.get("reply", "")):
    fails.append("الأجزاء ماتجمعتش: %r" % (r,))
bubble = getattr(w.chat, "_streamLab", None)
if bubble is None or "أول" not in bubble.text():
    fails.append("الفقاعة مابنتش مع الأجزاء: %r" % (bubble.text() if bubble else None))

# المسار مش متاح: بيرجع None عشان يروح للمسار العادي
def boom(req, timeout=None):
    raise OSError("مفيش اتصال")


zn.urllib.request.urlopen = boom
if w._stream_send("p1", "تاني") is not None:
    fails.append("المسار البديل مش شغال: لازم يرجّع None")

if fails:
    print("FAIL")
    for f in fails:
        print("  -", f)
    sys.exit(1)
print("ok: الرد بيوصل على أجزاء والفقاعة بتكبر، وفيه رجوع للمسار العادي")
