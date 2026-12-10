"""Internal in-process audit for the frozen build: --audit-in-process.

This is a checking tool, not a feature. It runs only when the flag is passed on
the command line, it never reads or writes the user's home (it makes its own
temporary one), and it writes its own JSON results file. The normal path never
imports this module.

The point is to measure the built program itself: the harness in tools/audit
runs the source tree, so a broken bundle can pass there and still be broken in
the exe. Here the checks run inside the same frozen process as the Qt window.

Rows so far (the small start):
  V/<page>[/<button>]  every button of every page is reachable at 900x620
  Q186/*               the flash-drive backup: field, button, and a real backup
  A/*                  the run used a separate home and left the user's alone
"""
import json
import os
import shutil
import socket
import subprocess
import sys
import tempfile
import time

FLAG = "--audit-in-process"
MIN_SCROLLBAR = 12   # a hairline you cannot see or grab is not a way to reach the rest


def _arg(args, name, default=""):
    try:
        return args[args.index(name) + 1]
    except (ValueError, IndexError):
        return default


def _has(args, name):
    return name in args


def free_port():
    s = socket.socket()
    try:
        s.bind(("127.0.0.1", 0))
        return int(s.getsockname()[1])
    finally:
        s.close()


def default_home():
    """The home the program would use for the real user, so we can prove we never touched it."""
    env = (os.environ.get("COMPANYAPP_HOME") or "").strip()
    if env:
        return env
    base = os.environ.get("LOCALAPPDATA") or os.path.expanduser("~")
    return os.path.join(base, "Zaynox")


def _stamp(path):
    try:
        st = os.stat(path)
        return [int(st.st_mtime_ns), int(st.st_size)]
    except OSError:
        return None


class Runner:
    def __init__(self, mod, app, args, backend):
        self.mod = mod
        self.app = app
        self.args = args
        self.backend = backend
        self.rows = []
        self.tmp = tempfile.mkdtemp(prefix="zaynox-audit-")
        self.home = os.path.join(self.tmp, "home")
        os.makedirs(self.home, exist_ok=True)
        self.out = _arg(args, "--audit-out") or os.path.join(
            tempfile.gettempdir(), "zaynox-audit-in-process.json")
        self.only_pages = [x.strip() for x in _arg(args, "--audit-pages").split(",") if x.strip()] or None
        try:
            self.limit = float(_arg(args, "--audit-limit", "240") or 240)
        except ValueError:
            self.limit = 240.0
        self.proc = None
        self.w = None
        self.project = ""
        self.port = ""
        self.t0 = time.time()
        self.started_at = time.strftime("%Y-%m-%dT%H:%M:%S")
        self.user_home = default_home()
        self.user_before = _stamp(self.user_home)
        # لوج الفحص في مجلد الفحص: مفيش أي كتابة في مجلد التثبيت ولا في home المستخدم
        try:
            self.mod.LOGPATH = os.path.join(self.tmp, "native.log")
        except Exception:
            pass

    # ---------------------------------------------------------------- rows
    def add(self, kind, cid, title, ok, note=""):
        st = "PASS" if ok else "FAIL"
        self.rows.append({"kind": kind, "id": cid, "title": title,
                          "status": st, "note": str(note or "")[:400]})

    # ------------------------------------------------------------- helpers
    def pump(self, ms=300):
        end = time.time() + ms / 1000.0
        while time.time() < end:
            self.app.processEvents()
            time.sleep(0.005)

    def reach(self, wd):
        """Can a person at the screen actually get to this widget?

        Visible, its real rectangle inside the window, and if it sits in a scroll
        area whose content overflows, that scrollbar must be visible and wide
        enough to grab. Same rule as tools/audit/audit.py reach().
        """
        from PySide6.QtWidgets import QAbstractScrollArea
        from PySide6.QtCore import QPoint
        w = self.w
        probs = []
        if wd is None:
            return False, "العنصر مش موجود"
        if wd.width() <= 2 or wd.height() <= 2:
            probs.append("حجمه صفر")
        if not wd.isVisible() or not wd.isVisibleTo(w):
            probs.append("مش ظاهر (isVisible=False)")
        areas = []
        anc = wd.parentWidget()
        while anc is not None and anc is not w:
            if isinstance(anc, QAbstractScrollArea):
                areas.append(anc)
            anc = anc.parentWidget()
        for a in w.findChildren(QAbstractScrollArea):
            vb = a.verticalScrollBar()
            if vb.value() != vb.minimum():
                vb.setValue(vb.minimum())
        self.pump(40)

        def inside():
            tl = wd.mapTo(w, QPoint(0, 0))
            br = wd.mapTo(w, QPoint(wd.width() - 1, wd.height() - 1))
            r = w.rect()
            return r.contains(tl) and r.contains(br), tl, br

        ok, tl, br = inside()
        if not ok:
            for a in areas:
                a.ensureWidgetVisible(wd, 4, 4)
            self.pump(140)
            ok, tl, br = inside()
            if not ok:
                r = w.rect()
                axes = []
                if tl.x() < r.left() or br.x() > r.right():
                    axes.append("أفقي")
                if tl.y() < r.top() or br.y() > r.bottom():
                    axes.append("رأسي")
                probs.append("مستطيله بره النافذة حتى بعد السكرول (%s)" % ("+".join(axes) or "غير محدد"))
            for a in areas:
                vb = a.verticalScrollBar()
                if vb.maximum() > vb.minimum():
                    if not vb.isVisible() or vb.width() < MIN_SCROLLBAR:
                        probs.append("محتاج سكرول والسكرول بار %s"
                                     % ("مش ظاهر" if not vb.isVisible()
                                        else "عرضه %dpx بس" % vb.width()))
        if probs or (wd.text().strip() == "ضيف حساب +" if hasattr(wd, "text") else False):
            r = w.rect()
            probs_text = ("button x=%d y=%d width=%d height=%d sizeHintWidth=%d; "
                          "window x=%d y=%d width=%d height=%d; inclusive button x=%d..%d y=%d..%d"
                          % (tl.x(), tl.y(), wd.width(), wd.height(), wd.sizeHint().width(),
                             r.x(), r.y(), r.width(), r.height(), tl.x(), br.x(), tl.y(), br.y()))
        else:
            probs_text = ""
        return (not probs), "; ".join(probs + ([probs_text] if probs_text else []))

    # --------------------------------------------------------------- steps
    def start_engine(self):
        bp = self.backend
        if not bp or not os.path.exists(bp):
            raise RuntimeError("مفيش محرك باك-إند جانب البرنامج (zaynox-backend)")
        self.port = str(free_port())
        env = dict(os.environ, COMPANYAPP_HOME=self.home, COMPANYAPP_PORT=self.port,
                   COMPANYAPP_NOBROWSER="1", COMPANYAPP_NO_AUTOUPDATE="1")
        log = open(os.path.join(self.tmp, "engine.log"), "w", encoding="utf-8")
        self.proc = subprocess.Popen([bp], env=env, stdout=log, stderr=subprocess.STDOUT)
        self.mod.PORT = self.port
        self.mod.BASE = "http://127.0.0.1:" + self.port
        end = time.time() + 45
        while time.time() < end:
            if self.mod.api("/api/version", timeout=1) is not None:
                return
            if self.proc.poll() is not None:
                raise RuntimeError("المحرك قفل قبل ما يرد (rc=%s)" % self.proc.returncode)
            time.sleep(0.2)
        raise RuntimeError("المحرك ماردش في 45 ثانية")

    def seed(self):
        """بيانات تجريبية في الـhome المنفصل: مشروع صغير بملفات، مفيش أي حاجة من عند المستخدم."""
        self.project = "audit-demo"
        self.mod.api("/api/projects/create", {"Name": self.project}, timeout=20)
        d = os.path.join(self.home, "projects", self.project)
        os.makedirs(d, exist_ok=True)
        with open(os.path.join(d, "README.md"), "w", encoding="utf-8") as f:
            f.write("# مشروع فحص\n\nبيانات تجريبية للفحص الداخلي بس.\n")
        with open(os.path.join(d, "sample.py"), "w", encoding="utf-8") as f:
            f.write("def total(a, b):\n    return a + b\n")

    def open_window(self):
        w = self.mod.MainWindow()
        w.apply_theme("نهار Day")
        w.backend_state = "online"
        w.current_project = self.project
        w.show()
        w.refresh(sync=True)
        self.w = w
        self.pump(900)

    def expand_sidebar(self):
        for title, _keys in getattr(self.mod, "NAV_GROUPS", ()):
            try:
                self.w.sidebar.toggle_group(title, force=True)
            except Exception:
                pass
        self.pump(120)

    def page_rows(self):
        from PySide6.QtWidgets import QPushButton
        w = self.w
        w.resize(900, 620)
        self.pump(400)
        self.expand_sidebar()
        keys = [p for p in w.pages.keys() if self.only_pages is None or p in self.only_pages]
        for pg in keys:
            if time.time() - self.t0 > self.limit:
                self.add("coverage", "V/%s" % pg, "صفحة %s اتقاست" % pg, False,
                         "الوقت خلص قبل ما الصفحة تتقاس")
                continue
            w.goto(pg)
            self.pump(250)
            btns = [b for b in w.pages[pg].findChildren(QPushButton)
                    if b.isVisible() and b.window() is w]
            bad = []
            geometry = []
            for b in btns:
                ok, note = self.reach(b)
                if pg == "models" and b.text().strip() == "ضيف حساب +" and note:
                    geometry.append(note)
                if ok:
                    continue
                txt = (b.text() or "").strip()[:18]
                bad.append("%s (%s)" % (txt, note))
                self.add("coverage", "V/%s/%s" % (pg, txt),
                         "زرار «%s» مرئي على 900×620 في صفحة %s" % (txt, pg), False, note)
            self.add("coverage", "V/%s" % pg,
                     "كل أزرار صفحة %s مرئية على 900×620" % pg, not bad,
                     (("%d من %d مش بيوصلوا" % (len(bad), len(btns))) if bad else "%d زرار" % len(btns))
                     + (" | ضيف حساب +: " + " / ".join(geometry) if geometry else ""))

    def layout_rows(self):
        """L/<page>: مفيش حاوية مكبوسة على 900×620.

        نفس مقياس تست test_layout_no_squeeze: لكل widget ظاهر عنده layout،
        max(layout.sizeHint, layout.minimumSize, widget.sizeHint) لازم يكون
        <= height + 3. المقياس ده هو اللي بيرصد القص اللي بيتشاف بالعين.
        """
        from PySide6.QtWidgets import QWidget, QAbstractScrollArea
        w = self.w
        w.resize(900, 620)
        self.pump(300)
        selected = None if self.only_pages is None else set(self.only_pages)
        selected_nav = None if selected is None else {w.page_alias.get(p, p) for p in selected}

        def measure(cid, title, root):
            if root is None or not root.isVisible():
                self.add("layout", cid, title, False, "القسم مش ظاهر بعد فتح الصفحة؛ القياس ما اتعملش")
                return
            bad = []
            measured = 0
            for c in [root] + root.findChildren(QWidget):
                if not c.isVisible() or isinstance(c, QAbstractScrollArea):
                    continue
                if c.objectName() == "qt_scrollarea_viewport":
                    continue
                lay = c.layout()
                if lay is None:
                    continue
                measured += 1
                want = max(lay.sizeHint().height(), lay.minimumSize().height(),
                           c.sizeHint().height())
                over = want - c.height()
                if over > 3:
                    bad.append("%s %d/%d (+%d)" % (c.objectName() or type(c).__name__,
                                                   c.height(), want, over))
                # A wrapped label's sizeHint encodes unwrapped width; use the layout minimum.
                wneed = lay.minimumSize().width()
                if wneed - c.width() > 3:
                    bad.append("عرض %s %d/%d" % (c.objectName() or type(c).__name__, c.width(), wneed))
            note = "حاويات اتقاست=%d" % measured
            if bad:
                note += " | " + "; ".join(bad[:3])
            self.add("layout", cid, title, measured > 0 and not bad, note)

        for pg, root in w.nav_pages.items():
            if selected_nav is not None and pg not in selected_nav:
                continue
            w.goto(pg)
            self.pump(200)
            measure("L/%s" % pg, "مفيش قسم مكبوس في صفحة %s على 900×620" % pg, root)
        for pg, root in w.pages.items():
            nav = w.page_alias.get(pg, pg)
            if selected is not None and pg not in selected and nav not in selected:
                continue
            w.goto(pg)
            self.pump(200)
            measure("L/section/%s" % pg, "القسم %s على 900×620 جوه صفحة %s" % (pg, nav), root)

    def backup_row(self):
        """Q186: النسخة الاحتياطية على فلاشة — من غير ما نلمس مسار حقيقي."""
        from PySide6.QtWidgets import QPushButton
        w = self.w
        w.resize(900, 620)
        w.goto("sett")
        self.pump(400)
        sett = getattr(w, "sett", None)
        field = getattr(sett, "driveIn", None)
        btn = getattr(sett, "driveBtn", None)
        self.add("regression", "Q186/field", "خانة مسار النسخة الاحتياطية موجودة",
                 field is not None, "الصفحة: الإعدادات")
        self.add("regression", "Q186/name", "خانة المسار ليها اسم ثابت لـUI Automation",
                 bool(field is not None and (field.accessibleName() or "").strip()),
                 (field.accessibleName() if field is not None else ""))
        ok, note = self.reach(btn)
        self.add("regression", "Q186/button", "زرار «اعمل نسخة» في الشاشة على 900×620", ok, note)
        dest = os.path.join(self.tmp, "usb")
        os.makedirs(dest, exist_ok=True)
        files = []
        if field is not None and btn is not None:
            field.setText(dest)
            try:
                btn.click()
            except Exception as e:
                note = "الدوس فشل: %s" % e
            end = time.time() + 40
            while time.time() < end:
                self.pump(150)
                try:
                    files = [f for f in os.listdir(dest) if f.startswith("zaynox-backup-")]
                except OSError:
                    files = []
                if files:
                    break
        self.add("regression", "Q186/backup", "النسخة بتتعمل فعلًا على المسار المكتوب",
                 bool(files), (files[0] if files else (note or "مفيش ملف نسخة في المسار")))

    def isolation_rows(self):
        after = _stamp(self.user_home)
        self.add("regression", "A/home", "الفحص شغال على home منفصل",
                 os.path.abspath(self.home) != os.path.abspath(self.user_home), self.home)
        self.add("regression", "A/user-home", "home المستخدم زي ما هو بعد الفحص",
                 after == self.user_before,
                 "قبل %r بعد %r" % (self.user_before, after))

    # ------------------------------------------------------------ run/write
    def run_all(self):
        self.add("coverage", "A/frozen", "الفحص شغال جوه نفس العملية المجمّدة",
                 bool(getattr(sys, "frozen", False)),
                 "sys.executable=%s" % sys.executable)
        try:
            self.start_engine()
            self.seed()
            self.open_window()
            self.page_rows()
            self.layout_rows()
            self.backup_row()
        finally:
            self.isolation_rows()
        return 0 if not [r for r in self.rows if r["status"] == "FAIL"] else 1

    def write(self):
        n_pass = len([r for r in self.rows if r["status"] == "PASS"])
        data = {
            "tool": "zaynox-audit-in-process",
            "format": 1,
            "started_at": self.started_at,
            "finished_at": time.strftime("%Y-%m-%dT%H:%M:%S"),
            "duration_s": round(time.time() - self.t0, 1),
            "exe": sys.executable,
            "frozen": bool(getattr(sys, "frozen", False)),
            "python": sys.version.split()[0],
            "home": self.home,
            "user_home": self.user_home,
            "engine_port": self.port,
            "project": self.project,
            "total": len(self.rows),
            "pass": n_pass,
            "fail": len(self.rows) - n_pass,
            "rows": self.rows,
        }
        try:
            d = os.path.dirname(os.path.abspath(self.out))
            if d:
                os.makedirs(d, exist_ok=True)
            with open(self.out, "w", encoding="utf-8") as f:
                json.dump(data, f, ensure_ascii=False, indent=2)
        except OSError as e:
            _say("audit-in-process: مش قادر أكتب ملف النتايج %r: %s" % (self.out, e))
            return False
        _say("audit-in-process: %d/%d rows passed, %d failed -> %s"
             % (n_pass, len(self.rows), len(self.rows) - n_pass, self.out))
        for r in self.rows:
            if r["status"] != "PASS":
                _say("  FAIL %s %s — %s" % (r["id"], r["title"], r["note"]))
        return True

    def cleanup(self):
        if self.w is not None:
            try:
                self.w.close()
            except Exception:
                pass
            self.w = None
        if self.proc is not None:
            try:
                self.proc.terminate()
                self.proc.wait(timeout=10)
            except Exception:
                try:
                    self.proc.kill()
                except Exception:
                    pass
            self.proc = None
        if not _has(self.args, "--audit-keep"):
            shutil.rmtree(self.tmp, ignore_errors=True)


def _say(line):
    """stdout مش مضمون في نسخة --windowed على ويندوز؛ الكلام على stderr لو مفيش stdout."""
    try:
        stream = sys.stdout or sys.stderr
    except Exception:
        return
    try:
        stream.write(line.rstrip() + "\n")
        stream.flush()
    except Exception:
        pass


def run(mod, app, args, backend):
    """بترجع كود الخروج: 0 لما كل الصفوف تعدّي، 1 لو فيه صف فشل أو الفحص نفسه وقع."""
    r = Runner(mod, app, args, backend)
    code = 1
    try:
        code = r.run_all()
    except Exception as e:
        import traceback
        r.add("defect", "A/crash", "الفحص الداخلي كمل من غير ما يقع", False,
              "%s: %s" % (type(e).__name__, e))
        try:
            traceback.print_exc()
        except Exception:
            pass
    finally:
        try:
            r.cleanup()
        except Exception:
            pass
        if not r.write():
            code = 1
    return code
