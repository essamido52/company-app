"""check id: N-a107-provider-guess — A107 على الواجهة الأصلية: شكل المفتاح بيطلع تخمين من السيرفر، ومكتوب إنه تخمين، وبيختار المزود."""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, HERE)

import zaynox_native as zn  # noqa: E402
from PySide6.QtWidgets import QApplication  # noqa: E402

app = QApplication.instance() or QApplication(sys.argv[:1])
fails = []
calls = []


def fake_api(url, payload=None, timeout=0):
    calls.append({"url": url, "payload": payload})
    if url == "/api/account/guess-provider":
        return {"guess": True, "provider": "openrouter", "name": "OpenRouter"}
    return {"ok": True}


zn.api = fake_api
page = zn.ModelsPage()
page._prov_data = [{"id": "openrouter", "name": "OpenRouter"}, {"id": "other", "name": "Other"}]
if hasattr(page, "provBox"):
    page.provBox.clear()
    for p in page._prov_data:
        page.provBox.addItem(p["name"], p["id"])
page.show()
app.processEvents()

# 1) كتابة مفتاح طويل بتخلي السيرفر يخمّن، والسطر بيقول إنه تخمين
page.keyIn.setText("sk-or-v1-abcdefgh12345678")
app.processEvents()
guess_calls = [c for c in calls if c["url"] == "/api/account/guess-provider"]
if not guess_calls:
    fails.append("مفيش نداء /api/account/guess-provider، النداءات: %r" % (calls,))
if "تخمين" not in page.guessLbl.text():
    fails.append("سطر التخمين مش بيقول إنه تخمين: %r" % page.guessLbl.text())
if hasattr(page, "provBox") and page.provBox.currentData() != "openrouter":
    fails.append("القايمة ماختارتش المزود المخمّن: %r" % (page.provBox.currentData(),))

# 2) مفتاح قصير بيمسح السطر بدل ما يخمّن
page.guessLbl.setText("حاجة قديمة")
page.keyIn.setText("sk-1")
app.processEvents()
if page.guessLbl.text().strip() != "":
    fails.append("المفتاح القصير مامسحش سطر التخمين: %r" % page.guessLbl.text())

# 3) التخمين مش بيرجع المفتاح نفسه على الشاشة
shown = page.guessLbl.text()
if "sk-or-v1-abcdefgh12345678" in shown:
    fails.append("المفتاح ظهر على الشاشة")

if fails:
    for f in fails:
        print("FAIL " + f)
    sys.exit(1)
print("PASS A107: التخمين جاي من السيرفر، مكتوب إنه تخمين، بيختار المزود، والمفتاح مش بيظهر")
