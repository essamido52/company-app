"""Regression: populated models and project tools fit a 900x620 window."""
import os
import sys
from pathlib import Path

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from PySide6.QtWidgets import QApplication, QPushButton, QScrollArea
import zaynox_native as zn

app = QApplication(sys.argv[:1])
win = zn.MainWindow()
win.resize(900, 620)
win.apply_theme("نهار Day")
win.show()


def settle():
    for _ in range(20):
        app.processEvents()


def fits(page):
    for sc in page.findChildren(QScrollArea):
        if sc.isVisible() and sc.widget() is not None:
            assert sc.widget().width() <= sc.viewport().width() + 1, (
                page.objectName(), sc.widget().width(), sc.viewport().width())


provider = {"id": "openrouter", "name": "OpenRouter"}
accounts = [{"ID": str(i), "Provider": "openrouter", "Label": name}
            for i, name in enumerate(("الحساب الرئيسي", "اسم حساب طويل " * 10,
                                      "A" * 90, "اختبار إضافي", "حساب العمل"))]
settle()
for count in (1, 5):
    win.models.render({"providers": [provider], "accounts": accounts[:count]})
    win.goto("settings")
    settle()
    fits(win.nav_pages["settings"])
    buttons = [b for b in win.models.findChildren(QPushButton) if b.isVisible() and b.text() == "ضيف حساب +"]
    assert len(buttons) == 1
    add = buttons[0]
    left = add.mapTo(win, add.rect().topLeft()).x()
    assert 0 <= left and left + add.width() <= win.width(), (count, left, add.width())
    assert len(win.models._accChecks) == count

win.ops.render([], "", {"accepted": 1, "total": 2}, [], ["notes.md"])
win.res.render({}, [{"path": "projects/z148-demo/__pycache__/sample.cpython-310.pyc", "size": 200, "packed": True}])
win.goto("run")
settle()
fits(win.nav_pages["run"])
win.close()
print("Populated models and project tools fit at 900x620")
