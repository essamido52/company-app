"""z228: تصدير الحزمة ما يقولش «اتحفظت» على حزمة فاضية أو على مشروع غلط.

1) رد سليم: الملف بيتكتب في Downloads باسم المشروع، ومحتواه هو اللي رجع، والرسالة فيها المسار.
2) رد فاضي (صفر بايت): مفيش ملف، ومفيش كلمة «اتحفظت» — ده مش حزمة.
3) السيرفر رفض: سبب السيرفر بيظهر، مش رسالة عامة.
4) اسم مشروع فيه شرطة أو نقطتين مايطلّعش الملف بره مجلد التنزيل.
"""
import io
import os
import sys
import tempfile
import urllib.error

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication


class Resp:
    def __init__(self, data):
        self.data = data

    def read(self):
        return self.data

    def __enter__(self):
        return self

    def __exit__(self, *a):
        return False


def main():
    app = QApplication(sys.argv[:1])
    home = tempfile.mkdtemp(prefix="zxexp")
    old_home = os.environ.get("HOME")
    os.environ["HOME"] = home
    os.environ["USERPROFILE"] = home
    dl = os.path.join(home, "Downloads")
    os.makedirs(dl, exist_ok=True)
    w = zn.MainWindow()
    w.backend_state = "online"
    w.resize(900, 620)
    w.show()
    app.processEvents()
    w.refresh = lambda *a, **k: None
    # كارت التصدير بيتبني في render صفحة التشغيل، فمن غير الرسم ده مفيش ghLbl
    w.ops.render({}, "", {}, [], [])
    app.processEvents()
    orig = zn.urllib.request.urlopen
    try:
        # 1) تصدير سليم
        payload = b"PK\x03\x04" + b"z" * 4096
        zn.urllib.request.urlopen = lambda *a, **k: Resp(payload)
        w.current_project = "proj-a"
        w.export_package()
        path = os.path.join(dl, "proj-a-package.zip")
        assert os.path.isfile(path), "الملف مش في Downloads: " + w.ops.ghLbl.text()
        assert open(path, "rb").read() == payload, "محتوى الحزمة مش هو اللي رجع"
        assert path in w.ops.ghLbl.text(), "الرسالة مش فيها المسار: " + w.ops.ghLbl.text()

        # 2) رد فاضي
        os.remove(path)
        zn.urllib.request.urlopen = lambda *a, **k: Resp(b"")
        w.export_package()
        msg = w.ops.ghLbl.text()
        assert not os.path.exists(path), "اتكتب ملف فاضي واتقال عليه اتحفظ"
        assert "اتحفظت" not in msg, "رد فاضي بيتقال عليه اتحفظت: " + msg

        # 3) السيرفر رفض بسبب
        def boom(*a, **k):
            raise urllib.error.HTTPError("u", 500, "boom", {}, io.BytesIO('{"error":"مفيش مشروع بالاسم ده"}'.encode()))
        zn.urllib.request.urlopen = boom
        w.export_package()
        msg = w.ops.ghLbl.text()
        assert "مفيش مشروع بالاسم ده" in msg, "سبب السيرفر مش ظاهر: " + msg

        # 4) اسم مشروع فيه محاولة خروج من المجلد
        zn.urllib.request.urlopen = lambda *a, **k: Resp(payload)
        w.current_project = "../../evil"
        w.export_package()
        msg = w.ops.ghLbl.text()
        bad = os.path.join(os.path.dirname(dl), "evil-package.zip")
        assert not os.path.exists(bad), "الحزمة اتحفظت بره مجلد التنزيل: " + bad
        assert os.path.dirname(os.path.abspath(msg.split("اتحفظت: ")[-1].split(" (")[0])) == dl or "اتحفظت" not in msg, "مسار غريب: " + msg
    finally:
        zn.urllib.request.urlopen = orig
        if old_home is None:
            os.environ.pop("HOME", None)
        else:
            os.environ["HOME"] = old_home
    print("PASS z228")


if __name__ == "__main__":
    main()
