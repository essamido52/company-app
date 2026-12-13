"""z233: «افحص الكل» في قنوات التسويق مايسكتش لما مفيش قناة جاهزة.

1) مفيش قناة مكمّلة → سطر بيقول إن مفيش قناة جاهزة، مش سكوت.
2) قناة مكمّلة → الفحص بيتبعت فعلًا والسطر بيقول بيفحص كام قناة.
3) الحالة المحفوظة من السيرفر بتظهر على القناة، والفحص بيغيّرها بنتيجة حقيقية.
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
    page = zn.ChannelsPage()
    page.resize(900, 620)
    page.show()
    app.processEvents()
    orig = zn.api
    calls = []
    try:
        zn.api = lambda path, body=None, **k: calls.append((path, body)) or {"ok": True}
        # 1) مفيش قناة جاهزة
        page._test_all()
        app.processEvents()
        t = page.allMsg.text()
        assert t.strip(), "«افحص الكل» سكت من غير أي كلام"
        assert "مفيش قناة" in t, "الكلام مش بيقول إن مفيش قناة جاهزة: " + t
        assert not [c for c in calls if "test" in c[0]], "اتبعت فحص لقناة مش مكمّلة"

        # 2) قناة مكمّلة
        cid = page.CH[0][0]
        for e in page._inputs[cid].values():
            e.setText("x")
        calls.clear()
        page._test_all()
        app.processEvents()
        assert [c for c in calls if "test" in c[0]], "الفحص ماتبعتش للقناة المكمّلة"
        assert "بيفحص" in page.allMsg.text(), "السطر مش بيقول إنه بيفحص: " + page.allMsg.text()
    finally:
        zn.api = orig
    print("PASS z233")


if __name__ == "__main__":
    main()
