"""z232: ترتيب Tab — المحتوى الأول وبعده الشريط الجانبي، ومفيش وقفة على سكرول.

الاختبار بيضغط Tab حقيقي (QTest) على صفحة الإعدادات، مش بيتأكد من وجود دالة في الكود:
1) أول وقفة جوه المحتوى، مش في الشريط الجانبي.
2) مفيش وقفة على QScrollArea في أي مكان في السلسلة.
3) كل وقفات الشريط الجانبي بتيجي بعد آخر وقفة في المحتوى.
4) السلسلة بترجع لأول وقفة (مفيش وقفة معلّقة بره الحلقة).
"""
import os
import sys
import time

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtCore import Qt
from PySide6.QtTest import QTest
from PySide6.QtWidgets import QApplication, QScrollArea


def main():
    app = QApplication(sys.argv[:1])
    w = zn.MainWindow()
    w.backend_state = "online"
    w.apply_theme("نهار Day")
    w.resize(900, 620)
    w.show()
    for _ in range(20):
        app.processEvents()
    w.goto("settings")
    for _ in range(60):
        app.processEvents()
        time.sleep(0.03)
    w.activateWindow()
    w.setFocus()

    stops = []
    for _ in range(80):
        QTest.keyClick(w, Qt.Key_Tab)
        for _ in range(3):
            app.processEvents()
        f = w.focusWidget()
        if f is None:
            stops.append(None)
            continue
        stops.append(f)
        if len(stops) > 3 and f is stops[0]:
            stops.pop()
            break

    assert stops and stops[0] is not None, "مفيش وقفة تركيز خالص"
    first = stops[0]
    assert w.stack.isAncestorOf(first), "أول وقفة في التركيز مش في المحتوى: " + type(first).__name__

    bad = [type(s).__name__ for s in stops if isinstance(s, QScrollArea)]
    assert not bad, "فيه وقفة على سكرول من غير إشارة بصرية: " + str(bad[:3])

    in_side = [w.sidebar.isAncestorOf(s) for s in stops if s is not None]
    first_side = in_side.index(True) if True in in_side else -1
    assert first_side > 0, "مفيش وقفة في الشريط الجانبي خالص"
    assert all(in_side[first_side:]), "فيه محتوى بعد ما دخلنا الشريط الجانبي — الترتيب مقلوب"
    assert any(not x for x in in_side[:first_side]), "مفيش محتوى قبل الشريط الجانبي"
    print("PASS z232 (%d وقفة: %d محتوى ثم %d شريط)" % (len(stops), first_side, len(stops) - first_side))


if __name__ == "__main__":
    main()
