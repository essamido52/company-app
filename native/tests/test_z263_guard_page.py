"""z263: صفحة «الحارس» في الواجهة — بدء/إيقاف + آخر 5 سطور من التقرير.

الاختبار بيشتغل على رد /api/guard/status نفسه (fake api): مفيش شبكة ومفيش
مشروع حقيقي. المطلوب: زرارين شغالين، حالة كل مشروع زي ما الخدمة قالتها،
آخر 5 سطور بس من التقرير، ومفيش «سليم» لمشروع لسه ماتفحصش.
"""
import os
import sys

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn
from PySide6.QtWidgets import QApplication, QLabel

fails = []


def check(cond, msg):
    if not cond:
        fails.append(msg)


def labels_of(box):
    """كل QLabel جوه الصندوق بالترتيب، سواء كان مباشر أو جوه صف."""
    out = []
    for i in range(box.count()):
        w = box.itemAt(i).widget()
        if w is None:
            continue
        if isinstance(w, QLabel):
            out.append(w)
            continue
        out.extend(w.findChildren(QLabel))
    return out


def main():
    app = QApplication(sys.argv[:1])
    zn.set_boot_phase(False)
    w = zn.MainWindow()

    # 1) أمر في لوحة Ctrl+K وصفحة مربوطة بصفحة «التشغيل»
    labels = [lbl for lbl, _fn in w.palette_items()]
    check(any("الحارس" in l for l in labels), "مفيش أمر «الحارس» في لوحة Ctrl+K")
    check(w.page_alias.get("guard") == "run", "صفحة الحارس مش جوه «التشغيل»: %r" % (w.page_alias.get("guard"),))
    secs = {s[0]: s[1] for k, _t, ss in zn.NAV_SECTIONS for s in ss}
    check(secs.get("guard") == "الحارس", "عنوان قسم الحارس غلط: %r" % (secs.get("guard"),))

    # 2) زرارين موجودين وبيتنادوا
    check(w.guard.startBtn.text().strip() == "ابدأ المراقبة", "نص زرار البدء غلط")
    check(w.guard.stopBtn.text().strip() == "وقّف المراقبة", "نص زرار الإيقاف غلط")

    # 3) حالة شغالة: العدد والفاصل من الخدمة نفسها
    rep = ["- p%d: سليم (آخر فحص 2026-12-16 20:0%d:00)" % (i, i) for i in range(1, 8)]
    st = {"running": True, "every": "5m0s", "ticks": 3, "report_at": "2026-12-16 20:07:00",
          "projects": ["z263probe"],
          "last": {"z263probe": {"at": "2026-12-16 20:07:00", "status": "healthy",
                                 "message": "المشروع سليم — مفيش أي تعديل"}},
          "report": rep}
    w.guard.render(st)
    run = w.guard.runLbl.text()
    check("شغال" in run, "سطر الحالة ماقالش شغال: %r" % run)
    check("5 دقايق" in run, "الفاصل مش زي الخدمة: %r" % run)
    check("3" in run, "عدد الدورات مش ظاهر: %r" % run)
    check(w.guard.startBtn.isEnabled() is False, "زرار البدء لسه شغال والحارس شغال")
    check(w.guard.stopBtn.isEnabled() is True, "زرار الإيقاف مش شغال والحارس شغال")

    # 4) آخر 5 سطور بس، بالترتيب، والأقدم بيتشال
    shown = [l.text() for l in labels_of(w.guard.repBox)]
    check(len(shown) == 5, "عدد سطور التقرير %d مش 5" % len(shown))
    check(shown == rep[-5:], "السطور المعروضة مش آخر 5: %r" % (shown,))

    # 5) مشروع سليم: الشارة «سليم» وسطر السبب ظاهر
    texts = [l.text() for l in labels_of(w.guard.projBox)]
    check("z263probe" in texts, "اسم المشروع مش ظاهر: %r" % (texts,))
    check(any("سليم" in t for t in texts), "شارة «سليم» مش ظاهرة: %r" % (texts,))

    # 6) مشروع لسه ماتفحصش: مابيقولش سليم
    w.guard.render({"running": False, "every": "5m0s", "ticks": 0, "projects": ["z263new"], "last": {},
                    "report": []})
    texts = [l.text() for l in labels_of(w.guard.projBox)]
    check(any("لسه ماتفحصش" in t for t in texts), "مشروع ماتفحصش ماقالش إنه ماتفحصش: %r" % (texts,))
    check(not any(t.strip() == "سليم" for t in texts), "مشروع ماتفحصش اتعرض على إنه سليم")
    check(w.guard.stopBtn.isEnabled() is False, "زرار الإيقاف شغال والحارس واقف")
    rep_txt = [l.text() for l in labels_of(w.guard.repBox)]
    check(any("لسه مفيش تقرير" in t for t in rep_txt), "تقرير فاضي مابيقولش إنه فاضي: %r" % (rep_txt,))

    # 7) مش قادر يتأكد ≠ سليم
    w.guard.render({"running": True, "every": "5m0s", "ticks": 1, "projects": ["z263bad"],
                    "last": {"z263bad": {"at": "2026-12-16 20:09:00", "status": "unknown",
                                         "message": "مش قادر أتأكد"}}, "report": []})
    texts = [l.text() for l in labels_of(w.guard.projBox)]
    check(any("مش قادر أتأكد" in t for t in texts), "الحالة المجهولة مش متقالة: %r" % (texts,))
    check(not any(t.strip() == "سليم" for t in texts), "حالة مجهولة اتعرضت على إنها سليمة")

    # 8) من غير مشروع: مابيضربش ومابيبعتش نداء
    paths = []

    def fake_api(path, payload=None, timeout=5, port=None):
        paths.append((path, payload))
        if path == "/api/guard/start":
            return {"ok": True, "message": "الحارس بدأ يراقب 1 مشروع"}
        if path == "/api/guard/stop":
            return {"ok": True, "message": "الحارس وقف"}
        return {}

    real_api = zn.api
    zn.api = fake_api
    try:
        w.current_project = ""
        w.guard_start()
        check(not paths, "من غير مشروع فيه نداء اتبعت: %r" % (paths,))
        check("اختار مشروع" in w.guard.stateLbl.text(), "من غير مشروع ماقالش اختار مشروع")

        # 9) مع مشروع: النداء الصح، والرسالة اللي رجعت من الخدمة
        w.current_project = "z263probe"
        refreshed = []
        w.refresh = lambda *a, **k: refreshed.append(1)
        w.guard_start()
        check(paths and paths[-1][0] == "/api/guard/start", "بدء الحارس مابعتش للخدمة: %r" % (paths,))
        check((paths[-1][1] or {}).get("project") == "z263probe", "المشروع مابعتش صح: %r" % (paths[-1],))
        check("الحارس بدأ" in w.guard.stateLbl.text(), "رسالة البدء مش زي الخدمة: %r" % w.guard.stateLbl.text())
        check(refreshed, "بعد البدء مفيش إعادة رسم")

        w.guard_stop()
        check(paths[-1][0] == "/api/guard/stop", "الإيقاف مابعتش للخدمة: %r" % (paths,))
        check("الحارس وقف" in w.guard.stateLbl.text(), "رسالة الإيقاف مش زي الخدمة: %r" % w.guard.stateLbl.text())

        # 10) الرسالة بتفضل بعد إعادة رسم (زي _apply_refresh)
        w.guard.render(st)
        zn.keep_status(w.guard, "stateLbl")
        check("الحارس وقف" in w.guard.stateLbl.text(), "الرسالة اتمسحت بعد إعادة الرسم")
    finally:
        zn.api = real_api

    # 11) الارتفاع الحقيقي: النص الملتف مايتقطعش في 900x620
    w.resize(900, 620)
    w.show()
    for _ in range(10):
        app.processEvents()
    w.goto("guard")
    for _ in range(10):
        app.processEvents()
    zn._fit_sections(w)
    for _ in range(6):
        app.processEvents()
    lay = w.guard.layout()
    want = max(lay.sizeHint().height(), lay.minimumSize().height())
    check(w.guard.height() >= want - 3,
          "صفحة الحارس ارتفاعها %d والمحتوى عايز %d" % (w.guard.height(), want))

    w.close()
    if fails:
        print("FAIL")
        for f in fails:
            print(" -", f)
        return 1
    print("OK: صفحة الحارس — بدء/إيقاف، حالة كل مشروع، آخر 5 سطور، ومفيش ادعاء سليم")
    return 0


sys.exit(main())
