"""A96: QR للموبايل جوه النافذة.

المولّد في Python لازم يطلع نفس مصفوفة مولّد الويب بالحرف (byte mode، ECC L،
نسخ 1-10). البصمات تحت اتحسبت من مولّد الويب نفسه (qrMake في src/app/ui/index.html)
بـ node، فالتطابق ده هو الإثبات إن الاتنين بيطلّعوا نفس الكود.
"""
import os, sys, hashlib
os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from PySide6.QtWidgets import QApplication
import zaynox_native as zn

WEB = {
    "http://192.168.1.5:8787/chat": "8a1eba5880c0465a593b5d4016c998c935730591dbf0bc845b09d57902989d8e",
    "http://10.0.0.7:8787/#dash": "fe19efb32f92fc671a1afe726eb9699fdda7cf48bc34008606a732de59214d24",
    "زينوكس": "3d8c6b87a3e89bcbfccc1e51867db6f85a4b4d069de39030716362e0976a1c60",
}


def fingerprint(text):
    q = zn.qr_matrix(text)
    assert q is not None, text
    raw = str(q["n"]) + "|" + str(q["v"]) + "|" + "".join(str(x) for row in q["m"] for x in row)
    return hashlib.sha256(raw.encode()).hexdigest()


for text, want in WEB.items():
    got = fingerprint(text)
    assert got == want, ("المصفوفة مختلفة عن مولّد الويب", text, got, want)

# شكل الكود: 3 علامات ركن، وحجم = 17+4*النسخة
q = zn.qr_matrix("http://192.168.1.5:8787/chat")
n = q["n"]
assert n == 17 + 4 * q["v"], (n, q["v"])
for (r0, c0) in ((0, 0), (0, n - 7), (n - 7, 0)):
    assert q["m"][r0][c0] == 1, "حد الركن مش أسود"
    assert q["m"][r0 + 1][c0 + 1] == 0, "الحلقة البيضا مش موجودة"
    assert q["m"][r0 + 3][c0 + 3] == 1, "مربع الركن الداخلي مش موجود"
assert zn.qr_matrix("x" * 400) is None, "النص الطويل لازم يترفض بدل كود غلط"

app = QApplication.instance() or QApplication(sys.argv[:1])
page = zn.SettingsPage()
page.render_lan({"ok": True, "urls": ["http://192.168.1.5:8787"], "loopback_only": False})
assert page.lanQr.isVisible() or page.lanQr.pixmap() is not None
assert not page.lanQr.pixmap().isNull(), "مفيش صورة QR"
assert page.lanUrl.text() == "http://192.168.1.5:8787/chat", page.lanUrl.text()
assert "واي فاي" in page.lanNote.text(), page.lanNote.text()

page.render_lan({"ok": False, "urls": ["http://127.0.0.1:8787"], "loopback_only": True,
                 "status": "الوصول من الشبكة مقفول"})
assert page.lanQr.pixmap().isNull() if page.lanQr.pixmap() else True
assert "مش هيوصل" in page.lanNote.text() or "مقفول" in page.lanNote.text(), page.lanNote.text()
print("PASS A96")
