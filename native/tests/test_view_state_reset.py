"""حالة العرض المتروكة بترجع لأصلها عند تغيير المشروع أو فتح الصفحة.

152: تلات أعراض من نفس السبب:
- نص بحث متروك في الشات كان بيفلتر كل الرسايل، فالشات يبقى فاضي و«فرّع»/«اسمع»
  ما يبقوش موجودين على أي رسالة (Q141/Q144).
- نص بحث متروك في صفحة المزودين كان بيخلي القايمة صفر صفوف رغم إن الـAPI راجع
  11 مزود (Q185).
- مرجع فقاعة «مفيش مزود» القديمة كان بيفضل في الـlayout فيتراكب مع الجديدة
  (DUP/chat).
"""
import os
import sys
from pathlib import Path

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

from PySide6.QtWidgets import QApplication, QLabel

import zaynox_native as zn

app = QApplication.instance() or QApplication(sys.argv[:1])
fails = []


def pump(n=15):
    for _ in range(n):
        app.processEvents()


def bubbles(chat):
    return [l for l in chat.msgLay.parentWidget().findChildren(QLabel)
            if l.objectName() in ("bubbleBot", "bubbleUser") and l.isVisible()]


zn.set_boot_phase(False)
zn.PORT, zn.BASE = "9", "http://127.0.0.1:9"   # مفيش محرك: الحالة بتتقاس من غير شبكة
w = zn.MainWindow()
w.apply_theme("نهار Day")
w.resize(900, 620)
w.show()
pump()

msgs = [{"who": "user", "text": "رسالة واحد", "ts": "2026-12-10T10:00:00"},
        {"who": "bot", "text": "رد واحد", "ts": "2026-12-10T10:00:05"},
        {"who": "user", "text": "رسالة تاني", "ts": "2026-12-10T10:01:00"}]

# ---- ١) بحث شات متروك
w.goto("chat")
pump()
w.chat.searchIn.setText("مفيش-حاجة-بالاسم-ده")
pump()
w.chat.render(msgs, True)
pump()
if bubbles(w.chat):
    fails.append("قبل التنضيف: البحث المتروك المفروض يفلتر كل حاجة (الاختبار نفسه مش مظبوط)")

w.pick_project("proj-b")
pump(30)
if w.chat.searchIn.text().strip():
    fails.append("بعد تغيير المشروع: خانة بحث الشات لسه فيها %r" % w.chat.searchIn.text())
shown = bubbles(w.chat)
if not shown:
    fails.append("بعد تغيير المشروع: مفيش ولا رسالة ظاهرة والشات فيه %d رسالة" % len(msgs))

# ---- ٢) بحث مزودين متروك
w.models._searchText = "zzz"
if getattr(w.models, "_searchBox", None) is not None:
    w.models._searchBox.setText("zzz")
pump()
w.goto("home")
pump()
w.goto("models")
pump(30)
if (getattr(w.models, "_searchText", "") or "").strip():
    fails.append("فتح صفحة المزودين: نص البحث لسه %r" % w.models._searchText)

# ---- ٣) فقاعة «مفيش مزود» قديمة
w.goto("chat")
pump()
w.chat.show_no_provider()
pump()
w.chat.render(msgs, True)
pump()
bots = [b for b in bubbles(w.chat) if b.objectName() == "bubbleBot"
        and "مفيش مزود" in (b.text() or "")]
if bots:
    fails.append("بعد الرندر: فقاعة «مفيش مزود» القديمة لسه في الـlayout (%d)" % len(bots))
if getattr(w.chat, "_noProv", None) is not None:
    fails.append("بعد الرندر: _noProv لسه شايل مرجع فقاعة متمسوحة")

if fails:
    print("FAIL %d" % len(fails))
    for f in fails:
        print("  " + f)
    sys.exit(1)
print("OK: بحث الشات والمزودين والفقاعة القديمة كلهم بيترجعوا لأصلهم")
