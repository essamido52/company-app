"""شاشة قنوات التسويق: الصفحة موجودة، كل قناة ليها خاناتها وزرار «جرّب»،
والفحص بخانات فاضية بيقول ناقص إيه بدل ما يبعت طلب فاضي للسيرفر."""
import os, sys, importlib.util
os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
from PySide6.QtWidgets import QApplication

app = QApplication.instance() or QApplication(sys.argv[:1])
spec = importlib.util.spec_from_file_location("zn", os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "zaynox_native.py"))
zn = importlib.util.module_from_spec(spec); sys.modules["zn"] = zn; spec.loader.exec_module(zn)

fails = []
w = zn.MainWindow(); w.resize(1044, 740); w.show(); app.processEvents()
w.apply_theme("نهار Day"); app.processEvents()
w.goto("mktch"); app.processEvents()
pg = getattr(w, "mktch", None)
if pg is None:
    fails.append("مفيش صفحة قنوات التسويق في النافذة")
else:
    if w.page_alias.get("mktch") != "marketing":
        fails.append("قسم قنوات التسويق مش جوه صفحة التسويق: %r" % (w.page_alias.get("mktch"),))
    ids = [c[0] for c in pg.CH]
    for cid in ("telegram", "facebook"):
        if cid not in ids:
            fails.append("القناة %s مش موجودة" % cid)
            continue
        if not pg._inputs.get(cid):
            fails.append("القناة %s مفيهاش خانات" % cid)
    # الفحص بخانات فاضية: رسالة واضحة، من غير أي طلب شبكة
    calls = []
    zn.api = lambda *a, **k: calls.append(a) or {}
    pg._test("telegram")
    msg = pg._res["telegram"].text()
    if "ناقص" not in msg:
        fails.append("الفحص بخانات فاضية ماقالش ناقص إيه: %r" % msg)
    if calls:
        fails.append("بعتنالطلب شبكة من غير بيانات")
    if pg._state["telegram"] is not False:
        fails.append("الحالة اتفترضت متصل من غير فحص")
    if pg.sumConnected.text().strip() != "0 / 2":
        fails.append("ملخص القنوات المتصلة غلط: %r" % pg.sumConnected.text())
    for cid, _n, _h, _f in pg.CH:
        if pg._pills[cid][0].text() != "مش متصل":
            fails.append("حالة %s مش المفروض تبقى متصل" % cid)

if fails:
    print("FAIL")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("PASS")
