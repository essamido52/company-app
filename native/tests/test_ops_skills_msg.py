"""«استورد مهارات» لازم يبان إنه عمل حاجة: رسالة ظاهرة جانب الزرار نفسه.

الفحص بيدوس الزرار ويبص على الشاشة. الرسالة كانت في سطر تحت الصفحة (بره الجزء الظاهر)،
فالضغط كان بيبان كأنه ماعملش حاجة.
"""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, HERE)

import zaynox_native as zn  # noqa: E402
from PySide6.QtWidgets import QApplication  # noqa: E402

app = QApplication.instance() or QApplication(sys.argv[:1])
fails = []

w = zn.MainWindow()
w.resize(1044, 740)
w.show()
w.apply_theme("نهار Day")
for _ in range(6):
    app.processEvents()

w.goto("ops")
for _ in range(6):
    app.processEvents()

ops = w.ops
# الصفحة بتبني أدواتها مع أول رسم
ops.render({}, "", {}, [], [], {})
for _ in range(4):
    app.processEvents()
if not hasattr(ops, "skMsg"):
    fails.append("مفيش سطر رسالة جانب زرار الاستيراد")
else:
    # 1) زرار من غير repo: لازم يقول اكتب owner/name في المكان الظاهر
    ops.skRepo.setText("")
    before = ops.skMsg.text()
    ops.skImportBtn.click()
    for _ in range(4):
        app.processEvents()
    after = ops.skMsg.text()
    if after == before or not after.strip():
        fails.append("الدوس من غير repo ماغيّرش الرسالة الظاهرة: %r" % after)
    if "owner/name" not in after:
        fails.append("الرسالة مش بتقول المطلوب: %r" % after)
    if not ops.skMsg.isVisible():
        fails.append("سطر الرسالة مش ظاهر")
    # الرسالة تظهر مرة واحدة على الصفحة، مش في سطرين تحت بعض
    from PySide6.QtWidgets import QLabel
    same = [l for l in ops.findChildren(QLabel) if l.isVisible() and l.text().strip() == after.strip()]
    if len(same) > 1:
        fails.append("الرسالة ظاهرة %d مرات على الصفحة: %r" % (len(same), after))
    # 1ب) «فعّل» و«وقّف» من غير مجموعة: كل واحد لازم يغيّر النص (مش نفس الجملة)
    seq = []
    for btn in (ops.skOnBtn, ops.skOffBtn):
        pre = ops.skMsg.text()
        btn.click()
        for _ in range(3):
            app.processEvents()
        post = ops.skMsg.text()
        seq.append(post)
        if post == pre or not post.strip():
            fails.append("زرار «%s» ماغيّرش الرسالة: %r" % (btn.text(), post))
    if len(set(seq)) == 1:
        fails.append("«فعّل» و«وقّف» بيكتبوا نفس الرسالة: %r" % (seq[0],))

    # 2) والزرار متوصل فعلًا: الدوس بينادي الاستيراد
    called = []
    real_handler = w.skills_import
    w.skills_import = lambda repo: called.append(repo)
    ops.on_skimport = w.skills_import
    ops.skImportBtn.click()
    for _ in range(3):
        app.processEvents()
    if not called:
        fails.append("الزرار مش متوصل بأي معالج")
    ops.on_skimport = real_handler

    # 3) استيراد ناجح: الرسالة بتفضل بعد إعادة الرسم
    real = zn.api
    zn.api = lambda path, payload=None, timeout=5, port=None: (
        {"ok": True, "added": 3, "license": "MIT"} if "/api/skills/import" in path
        else {"ok": True, "collections": [], "skills": []})
    try:
        ops.skRepo.setText("owner/skills")
        ops.skImportBtn.click()
        for _ in range(8):
            app.processEvents()
        txt = ops.skMsg.text()
        if "3" not in txt or "MIT" not in txt:
            fails.append("رسالة الاستيراد الناجح مش ظاهرة جانب الزرار: %r" % txt)
        if not ops.skMsg.isVisible():
            fails.append("رسالة الاستيراد الناجح مش ظاهرة")
    finally:
        zn.api = real

w.close()
if fails:
    print("FAIL")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("PASS")
