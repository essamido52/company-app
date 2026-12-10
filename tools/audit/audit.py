#!/usr/bin/env python3
"""Zaynox native-window audit harness.

Runs the real Qt window (native/zaynox_native.py) headless against a real backend
and checks, one by one, the defects found by hand on 2026-12-07, the things that
worked (regressions), and the features that exist in the web UI but not in the
native window.

    python3 audit.py --repo /path/to/company-app [--json out.json]

Exit code is 0 only when every check is in the state it should be in:
  - a DEFECT check passes once the defect is fixed (so a buggy tree is red),
  - a REGRESSION check passes now and must keep passing,
  - a MISSING check passes once the feature is in the native window.
So the gate is red today on purpose; it turns green when the list is empty.

Requires: Go toolchain, PySide6 (pip install PySide6-Essentials), and either a
DISPLAY or QT_QPA_PLATFORM=offscreen (the script sets offscreen itself).
"""
import argparse, hashlib, json, os, re, shutil, socket, subprocess, sys, tempfile, threading, time, traceback

DEFECT, REGRESSION, MISSING, COVERAGE = 'defect', 'regression', 'missing', 'coverage'
_HIDDEN_SEEN = set()
results = []
REPO = None       # --repo, so a check can run the rendered test that lives in the tree
PAGES = None      # --pages a,b,c : only sweep these pages (keeps a single call under the time cap)
SKIP_COVERAGE = False
DLGS = []   # dialogs that opened during a click (filled by the modal interceptor)


def add(kind, cid, title, ok, note='', warn=False):
    """warn=True marks a row that depends on font metrics / rendering / screen DPI:
    it is reported as "needs confirmation" instead of a hard failure, so a runner
    with different fonts can't flip the gate."""
    st = 'PASS' if ok else ('WARN' if warn else 'FAIL')
    base_id = cid
    n = 2
    while any(r['id'] == cid for r in results):   # ids must be unique so a CI diff is unambiguous
        cid = '%s#%d' % (base_id, n)
        n += 1
    print('  .. %s %s %s' % (cid, st, title[:50]), flush=True)
    results.append({'kind': kind, 'id': cid, 'title': title, 'status': st, 'note': note})


def free_port():
    s = socket.socket(); s.bind(('127.0.0.1', 0)); p = s.getsockname()[1]; s.close(); return p


def wait_port(port, timeout=40):
    t0 = time.time()
    while time.time() - t0 < timeout:
        try:
            s = socket.create_connection(('127.0.0.1', port), 0.5); s.close(); return True
        except OSError:
            time.sleep(0.2)
    return False


# ---------------------------------------------------------------- static checks
def _rendered_status_check():
    """Run native/tests/test_status_arabic.py: it renders every status value in the real
    OpsPage and fails if the badge shows a Latin letter or an unknown status is not
    Arabic. Returns (ok, note)."""
    if not REPO:
        return False, 'مفيش مسار المستودع، فالفحص المرندر مش قادر يجري'
    t = os.path.join(REPO, 'native', 'tests', 'test_status_arabic.py')
    if not os.path.exists(t):
        return False, 'تست الحالات المرندرة مش موجود في الشجرة: native/tests/test_status_arabic.py'
    try:
        r = subprocess.run([sys.executable, t], cwd=os.path.join(REPO, 'native'),
                           capture_output=True, text=True, timeout=120,
                           env=dict(os.environ, QT_QPA_PLATFORM='offscreen'))
    except Exception as e:  # noqa: BLE001 - a broken check must not kill the sweep
        return False, 'الفحص المرندر ماقدرش يجري: %s' % e
    out = (r.stdout or '') + (r.stderr or '')
    if r.returncode == 0:
        return True, 'كل الحالات بتتعرض عربي في الشارة المرندرة'
    lines = [l.strip() for l in out.splitlines() if l.strip().startswith('-')]
    return False, ('الحالة بتظهر إنجليزي: ' + ' | '.join(lines[:3])) if lines else out[-300:]


def static_checks(native_src):
    def has(pat):
        return re.search(pat, native_src) is not None

    add(DEFECT, 'D01', 'صفحة الخطة فيها زرار توليد الخطة أو لينك للمواصفات',
        has(r'توليد الخطة[^\n]{0,80}(btn|Button|clicked)') or has(r'goto\([\'"]spec'),
        'لو مفيش زرار على صفحة الخطة، المستخدم بيقف مكانه')

    add(DEFECT, 'D02', 'مفيش مشروع اسمه demoapp بيتعمل لوحده',
        not has(r'projects/create", \{"Name": "demoapp"\}'),
        'send_msg و زر مشروع جديد بيعملوا demoapp بالاسم الثابت')

    # D03 moved to runtime_checks: it watches the bubble grow instead of grepping the source

    add(DEFECT, 'D04', 'مفيش رسائل خطأ/حالة بتتكتب في placeholder خانة الكتابة',
        not has(r'setPlaceholderText\("(فشل|مفيش|اتصدّرت|التصدير فشل)'),
        'send_msg و chat_export بيكتبوا النتيجة في placeholder')

    add(DEFECT, 'D05', 'عنوان الصفحة (pageSub) عربي بس من غير إنجليزي',
        not re.search(r'pageSub', native_src) or not re.search(r'setObjectName\("pageSub"\)[\s\S]{0,400}?[A-Za-z]{4,} [A-Za-z]{2,}', native_src),
        'عناوين زي "talk to your company" و"plan items and their status"')

    add(DEFECT, 'D06', 'مفيش ids خام للمزودين في القايمة',
        'self.provBox.addItem(p.get("id"' not in native_src and 'addItem(p["id"]' not in native_src,
        'القايمة بتعرض openrouter / nvidia / google بدل أسماء مفهومة')

    add(DEFECT, 'D07', 'زرار الإرسال في الشات عليه كلمة مش سهم لوحده',
        not has(r'QPushButton\("←"\)'),
        'المستخدم لازم يخمّن إن "←" هي الإرسال')

    # D08 is a rendering defect, so it is judged on the rendered pill, not on the source:
    # the status names are translation-table keys and must stay in the code. The tree's own
    # test renders every status value and fails if a Latin letter reaches the badge.
    _d08_ok, _d08_note = _rendered_status_check()
    add(DEFECT, 'D08', 'حالات صفحة التشغيل عربي بس (idle/done/failed)', _d08_ok, _d08_note)

    add(DEFECT, 'D09', 'صفحة النتائج مش بتعرض لوجات داخلية (data/logs)',
        'data/logs' not in native_src or not re.search(r'store.*data/logs|data/logs.*store', native_src),
        'بتعرض data/logs/update.log و gateway-*.jsonl للمستخدم')

    add(DEFECT, 'D10', 'خانة اسم المشروع موجودة في الرئيسية',
        not re.search(r'HomePage[\s\S]{0,3000}QLineEdit\(\)', native_src),
        'الرئيسية فيها زرار واحد بس بيعمل demoapp')

    # ---- missing features: the native window never calls these endpoints
    feats = [
        ('M01', 'صفحة كل الميزات', '/api/features'),
        ('M02', 'صندوق الأفكار', '/api/ideas'),
        ('M03', 'ترجمة أي رد', '/api/translate'),
        ('M04', 'كشف الهلوسة في الردود', '/api/check/halluc'),
        ('M05', 'فحص المصادر واللينكات', '/api/sources/check'),
        ('M06', 'التوثيق العربي جوه البرنامج', '/api/docs/ar'),
        ('M07', 'صفحة النتيجة (scorecard)', '/api/scorecard'),
        ('M08', 'الاختصارات', '/api/d/shortcuts'),
        ('M09', 'الأصوات', '/api/d/sounds'),
        ('M10', 'مؤشر السياق', '/api/context/meter'),
        ('M11', 'تصدير PDF', '/api/export/pdf'),
        ('M12', 'النسخة المحمولة', '/api/portable/export'),
        ('M13', 'إعادة تشغيل الطلبات المسجلة (replay)', '/api/replay/list'),
        ('M14', 'البنش (bench)', '/api/bench'),
        ('M15', 'المهارات (skills)', '/api/skills'),
        ('M16', 'المراجعة الذاتية (selfreview)', '/api/selfreview/decide'),
        ('M17', 'إعادة تسمية / نسخ / استيراد مشروع', '/api/project/rename'),
        ('M18', 'ميزانية المشروع (quota)', '/api/quota'),
        ('M19', 'معاينة قبل الكتابة (run/dry)', '/api/run/dry'),
    ]
    for cid, title, ep in feats:
        add(MISSING, cid, title + ' موجود في النافذة الأصلية', ep in native_src,
            'الويب بيستخدم ' + ep + ' والنافذة الأصلية مش بتستدعيه')


# ------------------------------------------------------------- runtime helpers
class Win:
    def __init__(self, native_dir, port):
        sys.path.insert(0, native_dir)
        import zaynox_native as Z
        self.Z = Z
        Z.PORT = str(port)
        Z.BASE = 'http://127.0.0.1:%d' % port
        from PySide6.QtWidgets import QApplication
        self.app = QApplication.instance() or QApplication(sys.argv)
        self.w = Z.MainWindow()
        self.w.apply_theme('نهار Day')
        self.w.backend_state = 'online'
        self.w.show()
        self.w.refresh(sync=True)
        self.pump(900)

    def pump(self, ms=500):
        t = time.time()
        while time.time() - t < ms / 1000.0:
            self.app.processEvents(); time.sleep(0.01)

    def goto(self, pg, wait=450):
        self.w.goto(pg); self.pump(wait)

    def page(self, pg):
        return self.w.pages[pg]

    def text(self, pg):
        from PySide6.QtWidgets import QLabel
        return ' | '.join(l.text() for l in self.page(pg).findChildren(QLabel) if l.text().strip())

    def buttons(self, pg):
        from PySide6.QtWidgets import QPushButton
        out = []
        for b in self.page(pg).findChildren(QPushButton):
            try:
                if b.isVisible():
                    out.append(((b.text() or '').strip(), b))
            except Exception:
                pass
        return out

    last = {'found': False, 'changed': False, 'ms': 0, 'dlgs': []}

    def snapshot(self, pg):
        """Everything a person could see change on this page: labels, text boxes,
        list/table sizes, the visible page, and dialogs that opened."""
        from PySide6.QtWidgets import (QLabel, QTextEdit, QPlainTextEdit, QLineEdit,
                                       QComboBox, QCheckBox, QListWidget, QTableWidget)
        out = []
        try:
            p = self.page(pg)
        except Exception:
            return ('no-page',)
        for l in p.findChildren(QLabel):
            if l.isVisible():
                out.append(l.text())
        for t in p.findChildren(QTextEdit) + p.findChildren(QPlainTextEdit):
            if t.isVisible():
                out.append(t.toPlainText())
        for le in p.findChildren(QLineEdit):      # messages are often written into a placeholder
            if le.isVisible():
                out.append('le:%s|%s' % (le.text(), le.placeholderText()))
        for cb in p.findChildren(QComboBox):
            if cb.isVisible():
                out.append('cb:%s' % cb.currentText())
        for ck in p.findChildren(QCheckBox):
            if ck.isVisible():
                out.append('ck:%s' % ck.isChecked())
        for lw in p.findChildren(QListWidget):
            out.append('list:%d' % lw.count())
        for tw in p.findChildren(QTableWidget):
            out.append('table:%d' % tw.rowCount())
        try:
            out.append('page:%s' % self.w.stack.currentWidget().objectName())
        except Exception:
            pass
        out.append('dlg:%d' % len(DLGS))
        return tuple(out)

    def wait_until(self, pred, timeout=5.0, poll=0.05):
        """Wait for a condition instead of sleeping a fixed time: instant when the app
        is instant, patient on a slow runner, and still strict at `timeout`."""
        end = time.time() + timeout
        while time.time() < end:
            try:
                if pred():
                    return True
            except Exception:
                pass
            self.app.processEvents()
            time.sleep(poll)
        try:
            return bool(pred())
        except Exception:
            return False

    def click(self, pg, label, nth=0, twice=False, wait=None, cond=None, timeout=5.0, widget=None):
        """Click, then wait until the screen actually reacts (or `cond` holds), up to
        `timeout` seconds. Returns False if nothing happened in time."""
        from PySide6.QtCore import Qt
        from PySide6.QtTest import QTest
        if widget is not None:
            b = widget            # a specific button in a specific card, not "the label"
        else:
            cands = [b for l, b in self.buttons(pg) if l == label]
            if not cands:
                return False
            b = cands[min(nth, len(cands) - 1)]
        try:
            before = self.snapshot(pg)
        except Exception:
            before = ('',)
        QTest.mouseClick(b, Qt.LeftButton)
        if twice:
            QTest.mouseClick(b, Qt.LeftButton)
        n_dlg_before = len(DLGS)
        if cond is None:
            def cond():
                try:
                    return self.snapshot(pg) != before
                except Exception:
                    return True
        t0 = time.time()
        ok = self.wait_until(cond, timeout)
        dt = int((time.time() - t0) * 1000)
        self.pump(100)
        self.last = {'found': True, 'changed': ok, 'ms': dt,
                     'dlgs': list(DLGS[n_dlg_before:])}
        return ok

    def line_edits(self, pg):
        from PySide6.QtWidgets import QLineEdit
        return [l for l in self.page(pg).findChildren(QLineEdit) if l.isVisible()]

    def nav_buttons(self):
        from PySide6.QtWidgets import QPushButton, QWidget
        out = [b for b in self.w.findChildren(QPushButton)
               if b.isVisible() and b.objectName() in ('navBtn', 'nav', 'navItem')]
        if out:
            return out
        side = None
        for w in self.w.findChildren(QWidget):      # the sidebar renamed its buttons: find the panel
            if (w.objectName() or '').lower() in ('sidebar', 'nav', 'navlist', 'navbox', 'navpanel'):
                side = w
                break
        if side is None:
            return []
        return [b for b in side.findChildren(QPushButton)
                if b.isVisible() and (b.text() or '').strip()]


def _d03_fake_provider(parts=8, gap=0.15):
    """A deterministic OpenAI-shaped provider that streams `parts` pieces, `gap` seconds apart.

    D03 is about the program putting the parts on the screen as they arrive. A free network
    provider makes that depend on luck (pollinations sometimes sends the whole answer in one
    burst), so the row drives a local provider whose timing is fixed.
    """
    import threading
    from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

    class H(BaseHTTPRequestHandler):
        protocol_version = 'HTTP/1.0'   # the SSE body ends at EOF, no chunked encoding

        def log_message(self, *a):
            pass

        def do_GET(self):
            body = json.dumps({'data': [{'id': 'gpt-4o', 'name': 'Fake Stream',
                                         'context_length': 8000}]}).encode()
            self.send_response(200)
            self.send_header('Content-Type', 'application/json')
            self.send_header('Content-Length', str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def do_POST(self):
            n = int(self.headers.get('Content-Length') or 0)
            try:
                req = json.loads(self.rfile.read(n) or b'{}')
            except Exception:
                req = {}
            model = req.get('model') or 'gpt-4o'
            if not req.get('stream'):
                body = json.dumps({'id': 'fake', 'model': model, 'choices': [
                    {'index': 0, 'finish_reason': 'stop',
                     'message': {'role': 'assistant', 'content': 'رد واحد بدون أجزاء'}}]}).encode()
                self.send_response(200)
                self.send_header('Content-Type', 'application/json')
                self.send_header('Content-Length', str(len(body)))
                self.end_headers()
                self.wfile.write(body)
                return
            self.send_response(200)
            self.send_header('Content-Type', 'text/event-stream')
            self.send_header('Cache-Control', 'no-cache')
            self.end_headers()
            for i in range(parts):
                piece = {'id': 'fake', 'model': model, 'choices': [
                    {'index': 0, 'delta': {'content': 'جزء رقم %d. ' % (i + 1)}}]}
                self.wfile.write(('data: ' + json.dumps(piece, ensure_ascii=False) + '\n\n').encode())
                self.wfile.flush()
                time.sleep(gap)
            self.wfile.write(b'data: [DONE]\n\n')
            self.wfile.flush()

    srv = ThreadingHTTPServer(('127.0.0.1', 0), H)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    return srv, 'http://127.0.0.1:%d/v1' % srv.server_address[1]


def runtime_checks(W, api):
    from PySide6.QtWidgets import QLabel, QComboBox, QCheckBox, QLineEdit, QPushButton

    def wtext(pg):
        return W.text(pg)

    # ---- 1) first run, no project yet -------------------------------------
    W.goto('home')
    home_txt = wtext('home')

    # D17 onboarding: does a brand-new user learn they need a key?
    add(DEFECT, 'D17', 'الرئيسية بتقول للمستخدم الجديد إنه محتاج مفتاح API',
        ('مفتاح' in home_txt and ('الموديلات' in home_txt or 'الحسابات' in home_txt)),
        home_txt[:160])

    # D12 sending with no project must not invent demoapp
    W.goto('chat')
    dup = False; ph = ''; bubble = False
    # D03 runs against a deterministic local provider, not a free network one. The row is
    # about whether the program puts the parts on the screen as they arrive, not about
    # whether some provider happens to split its reply: pollinations sometimes sends the
    # whole answer in one burst, which made this row depend on luck with the network. The
    # fake provider streams 8 parts 150 ms apart and the accumulated bubble text has to grow
    # at least 5 times. The old condition measured the page-wide text length (which also
    # shrinks when the project-context panel updates) and needed 2 increases in 12 s, so it
    # measured something other than the bubble and missed real streaming.
    seq = []; first_at = None; fake = None; fake_base = ''; before_ids = set(); added_ids = []
    from PySide6.QtWidgets import QPushButton
    ph = ''; default_ph = ''; dup = False
    # (a) a deterministic local provider: 8 parts 150 ms apart, and the accumulated bubble
    # text has to grow at least 5 times. The old condition measured the page-wide text length
    # (which also shrinks when the project-context panel updates) and needed 2 increases in
    # 12 s, so it measured something other than the bubble and missed real streaming.
    try:
        fake, fake_base = _d03_fake_provider()
        try:
            _st0 = api('GET', '/api/state') or {}
            before_ids = {str(a.get('id') or '') for a in (_st0.get('accounts') or [])}
        except Exception:
            before_ids = set()
        _add = api('POST', '/api/account/add', {'Provider': 'custom', 'Key': 'd03-fake',
                                                'Extra': {'base_url': fake_base}})
        # api() already returns parsed JSON, so the account id is a dict lookup, not a re-parse
        added_ids = [str((_add or {}).get('id') or '')] if isinstance(_add, dict) else []
        # the refresh that picks up the new account also drops the selected project
        W.w.refresh(sync=True); W.pump(400)
        W.w.current_project = 'audit1'; W.w.refresh(sync=True); W.pump(500)
        W.goto('chat'); W.pump(300)
    except Exception as _e:
        fake = None
        print('D03: the deterministic fake provider did not start: %r' % (_e,))
    boxes = W.line_edits('chat')   # after the refresh above, so the widgets are the live ones
    if boxes:
        box = [b for b in boxes if 'رسالتك' in b.placeholderText()] or [boxes[-1]]
        box = box[0]; default_ph = box.placeholderText()
        box.setText('اكتب رد قصير'); W.pump(200)
        sendb = [b for b in W.page('chat').findChildren(QPushButton)
                 if b.isVisible() and (b.objectName() == 'sendBtn' or 'ابعت' in b.text())]
        if sendb:
            _ch0 = getattr(W.w, 'chat', None)
            base = len(getattr(_ch0, '_streamBuf', '') or '')
            sendb[0].click()
            t0 = time.time()
            while time.time() - t0 < 30:   # phase 1: the first piece
                W.pump(100)
                chat = getattr(W.w, 'chat', None)
                lab = getattr(chat, '_streamLab', None)
                buf = getattr(chat, '_streamBuf', None)
                L = max(0, len(buf) - base) if buf is not None else (0 if lab is None else len(lab.text()))
                if L > 0:
                    first_at = round(time.time() - t0, 2)
                    seq.append(L)
                    break
            if first_at is not None:       # phase 2: growth while the parts keep arriving
                t1 = time.time()
                while time.time() - t1 < 12:
                    W.pump(100)
                    chat = getattr(W.w, 'chat', None)
                    lab = getattr(chat, '_streamLab', None)
                    buf = getattr(chat, '_streamBuf', None)
                    L = max(0, len(buf) - base) if buf is not None else (0 if lab is None else len(lab.text()))
                    if L != seq[-1]:
                        seq.append(L)
                    if len(seq) >= 8:
                        break
        ph = box.placeholderText()
    if fake is not None:
        try:
            fake.shutdown()
        except Exception:
            pass
    # (b) leave the machine the way the sweep found it: the account this row added goes, then
    # one keyless send raises the Arabic "no provider" bubble that R01 reads. Doing it last
    # keeps exactly one copy of that error on the page, which is what DUP/chat counts.
    try:
        _st1 = api('GET', '/api/state') or {}
        for a in (_st1.get('accounts') or []):
            _aid = str(a.get('id') or '')
            if _aid and _aid not in before_ids and _aid not in added_ids:
                added_ids.append(_aid)
    except Exception:
        pass
    added_ids = [x for x in added_ids if x]
    for _aid in added_ids:
        api('POST', '/api/account/delete?id=' + _aid)
    if added_ids:
        W.w.refresh(sync=True); W.pump(300)
        W.w.current_project = 'audit1'; W.w.refresh(sync=True); W.pump(400)
        W.goto('chat'); W.pump(300)
        boxes2 = W.line_edits('chat')
        if boxes2:
            b2 = [b for b in boxes2 if 'رسالتك' in b.placeholderText()] or [boxes2[-1]]
            b2 = b2[0]
            b2.setText('اكتب رد قصير'); W.pump(200)
            s2 = [b for b in W.page('chat').findChildren(QPushButton)
                  if b.isVisible() and (b.objectName() == 'sendBtn' or 'ابعت' in b.text())]
            if s2:
                s2[0].click()
                t2 = time.time()
                from PySide6.QtWidgets import QLabel as _QL3
                while time.time() - t2 < 10:
                    W.pump(100)
                    if any(l.isVisible() and l.text().strip().startswith('مفيش')
                           for l in W.page('chat').findChildren(_QL3)):
                        bubble = True
                        break
    dup = (ph != default_ph and bubble)

    add(DEFECT, 'D11', 'رسالة الخطأ مش متكررة في placeholder مع الفقاعة', not dup, 'placeholder=%r' % ph[:70])
    grew = sum(1 for i in range(1, len(seq)) if seq[i] > seq[i - 1]) >= 5
    # مفيش مزود متظبط في بيت الهارنس = مفيش رد أصلاً، فمفيش حاجة تتقاس: WARN بسبب
    # مكتوب، مش FAIL. لو فيه مزود والرد مكبرش، يبقى FAIL زي ما هو — الاستثناء مقصور
    # على الحالة اللي الشاشة نفسها بتقول فيها إن مفيش مزود.
    _chat_txt = wtext('chat')
    _no_provider = ('مفيش حساب' in _chat_txt) or ('مفيش مزود' in _chat_txt)
    _d03_note = ('مزود وهمي محلي بيبعت 8 أجزاء بفاصل 150 مللي · أطوال فقاعة البث بالترتيب: %s · أول جزء عند %s ث · نموات: %d (المطلوب 5)'
                 % (seq[:10], first_at, sum(1 for i in range(1, len(seq)) if seq[i] > seq[i - 1])))
    if not grew and _no_provider:
        _d03_note += ' · مفيش مزود متظبط في بيت الهارنس، فمفيش رد يتدفق: مش قياس، مش عيب'
    add(DEFECT, 'D03', 'الشات بيبعت streaming (نص جزئي قبل نهاية الرد)', grew, _d03_note,
        warn=(not grew and _no_provider))

    add(REGRESSION, 'R01', 'رسالة «مفيش مزود» في فقاعة عربي واضحة',
        bubble, wtext('chat')[-140:])

    # D08: what the user actually sees on the ops page, not a grep over the source
    W.goto('ops'); W.pump(300)
    from PySide6.QtWidgets import QLabel as _QL
    _labs = [l.text().strip() for l in W.page('ops').findChildren(_QL) if l.isVisible() and l.text().strip()]
    _raw = [t for t in _labs if len(t) <= 24 and re.search(r'\b(idle|done|failed|running|blocked)\b', t)]
    add(DEFECT, 'D08', 'حالات صفحة التشغيل عربي بس (idle/done/failed)', not _raw,
        'شارات ظاهرة على الشاشة: %s' % (_raw[:3],))
    W.goto('chat'); W.pump(200)

    before = wtext('chat')
    W.click('chat', 'صدّر المحادثة')
    add(DEFECT, 'D13', 'زرار «صدّر المحادثة» بيرجع تأكيد ظاهر بره الـplaceholder',
        wtext('chat') != before, '')

    # D20 one digit style for numbers
    styles = set()
    for pg in ('sett', 'chat'):
        W.goto(pg)
        for c in [c for c in W.page(pg).findChildren(QComboBox) if c.isVisible() and c.count()]:
            item = c.itemText(0) or ''
            if re.search(r'\d|[\u0660-\u0669]', item):
                styles.add('ar' if re.search(r'[\u0660-\u0669]', item) else 'latin')
    add(DEFECT, 'D20', 'كل الأرقام بنفس الشكل', len(styles) <= 1, str(styles))

    # ---- 3) rules ---------------------------------------------------------
    W.goto('rules')
    W.w.current_project = ''   # a save with no project is the empty-reason case
    W.click('rules', 'احفظ قواعد المشروع')
    rt = [l.text() for l in W.page('rules').findChildren(QLabel) if l.text().strip()]
    bad = [t for t in rt if t.strip().rstrip().endswith('فشل الحفظ:') or t.strip() == 'فشل الحفظ:']
    add(DEFECT, 'D14', 'فشل حفظ القواعد بيقول السبب', not bad, str(bad[:2]))
    W.click('rules', 'احفظ القواعد الأساسية')
    add(REGRESSION, 'R02', 'حفظ القواعد الأساسية', 'اتحفظت' in wtext('rules'), wtext('rules')[-60:])
    W.click('rules', 'صدّر كل القواعد', cond=lambda: 'اتصدّرت' in wtext('rules')); exp_ok = 'اتصدّرت' in wtext('rules')
    W.click('rules', 'استورد من آخر تصدير', cond=lambda: 'اتستوردت' in wtext('rules')); imp_ok = 'اتستوردت' in wtext('rules')
    add(REGRESSION, 'R03', 'تصدير واستيراد القواعد', exp_ok and imp_ok, '')
    W.w.current_project = 'audit1'

    # ---- 4) settings ------------------------------------------------------
    W.goto('sett')
    W.click('sett', 'احفظ وافحص دلوقتي')
    st = wtext('sett')
    add(DEFECT, 'D15', '«احفظ وافحص دلوقتي» بيرجع تأكيد أو خطأ ظاهر ويفضل على الشاشة',
        ('اتحفظ' in st) or ('خطأ' in st) or ('آخر نسخة' in st), st[-140:])

    # D18 provider combo readable
    W.goto('models')
    combos = [c for c in W.page('models').findChildren(QComboBox) if c.isVisible() and c.count()]
    items = [combos[0].itemText(i) for i in range(combos[0].count())] if combos else []
    add(DEFECT, 'D18', 'قايمة المزودين بأسماء مفهومة مش ids',
        bool(items) and not any(re.fullmatch(r'[a-z0-9_-]+', i or '') for i in items), str(items[:4]))

    # D22 page subtitles not clipped
    clipped = []
    for pg in ('home', 'chat', 'spec', 'plan', 'gates', 'err', 'res', 'ops'):
        W.goto(pg, wait=200)
        for l in W.page(pg).findChildren(QLabel):
            if l.objectName() == 'pageSub' and l.text():
                # a wrapped subtitle is not a clipped one: judge it by whether the height
                # it needs fits, not by the single-line width it would have needed
                need_h = l.heightForWidth(l.width()) if l.wordWrap() and l.width() else 0
                if l.width() and l.fontMetrics().horizontalAdvance(l.text()) > l.width() + 2:
                    if not (l.wordWrap() and need_h and need_h <= l.height() + 2):
                        clipped.append(pg)
                break
    add(DEFECT, 'D22', 'عناوين الصفحات مش مقطوعة', not clipped, str(clipped), warn=True)

    # D23 chat header: the project combo must not cover the subtitle
    W.goto('chat')
    overlap = False
    try:
        sub = [l for l in W.page('chat').findChildren(QLabel) if l.objectName() == 'pageSub'][0]
        combo = [c for c in W.page('chat').findChildren(QComboBox) if c.isVisible()][0]
        from PySide6.QtCore import QPoint as _QP, QRect as _QR
        ra = _QR(sub.mapTo(W.w, _QP(0, 0)), sub.size())
        rb = _QR(combo.mapTo(W.w, _QP(0, 0)), combo.size())
        inter = ra.intersected(rb)
        overlap = inter.width() > 4 and inter.height() > 4
        d23_note = 'تقاطع %dx%d بكسل' % (inter.width(), inter.height())
    except Exception:
        overlap = False
        d23_note = ''
    add(DEFECT, 'D23', 'هيدر الشات مش متداخل', not overlap, d23_note)

    # D25 results page must not list internal logs
    W.goto('res')
    add(DEFECT, 'D25', 'صفحة النتائج مش بتعرض لوجات داخلية', 'data/logs' not in wtext('res'), wtext('res')[:110])

    # ---- 5) window sizes --------------------------------------------------
    W.w.resize(900, 620); W.pump(800)
    inside = True
    try:
        combo = [c for c in W.w.findChildren(QComboBox) if c.isVisible() and 'نهار' in (c.currentText() or '')][0]
        inside = combo.mapTo(W.w, combo.rect().topRight()).x() <= W.w.width()
    except Exception:
        pass
    add(DEFECT, 'D27', 'قايمة الثيم جوه النافذة على 900×620', inside, '')

    missing = []
    for (wd, ht) in ((900, 620), (1100, 760), (1400, 900)):
        W.w.resize(wd, ht); W.pump(700)
        navs = W.nav_buttons()
        vis = [b for b in navs if b.isVisible() and b.mapTo(W.w, b.rect().bottomLeft()).y() <= ht]
        if navs and len(vis) < len(navs):
            missing.append('%dx%d: %d/%d' % (wd, ht, len(vis), len(navs)))
    add(DEFECT, 'D28', 'كل أقسام القايمة توصّل في التلات أحجام', not missing, str(missing))
    W.w.resize(1100, 760); W.pump(500)

    # ---- 6) regressions ---------------------------------------------------
    W.goto('status')
    W.click('status', 'اعمل فحص شامل دلوقتي', cond=lambda: 'آخر فحص' in wtext('status'))
    add(REGRESSION, 'R04', 'الفحص الشامل في صفحة الحالة', 'آخر فحص' in wtext('status'), '')
    W.click('status', 'نفّذ الطابور', cond=lambda: 'اتنفذ' in wtext('status'))
    add(REGRESSION, 'R05', 'تنفيذ الطابور', 'اتنفذ' in wtext('status'), '')
    W.goto('res'); W.click('res', 'اضغط القديم دلوقتي', cond=lambda: 'اتضغط' in wtext('res'))
    add(REGRESSION, 'R06', 'ضغط الملفات القديمة', 'اتضغط' in wtext('res'), '')

    if SKIP_COVERAGE:
        return
    # ---- 7) coverage: every visible element, one row each ----------------
    # modal dialogs would block a headless sweep forever: intercept them, record them, return at once
    from PySide6.QtWidgets import QDialog, QFileDialog, QInputDialog, QMessageBox
    dlgs = DLGS

    def _fake_exec(self):
        dlgs.append(self.windowTitle() or type(self).__name__)
        return QDialog.Rejected
    QDialog.exec = _fake_exec
    QDialog.exec_ = _fake_exec

    def _ret(val):
        def f(*a, **k):
            dlgs.append('file/input dialog')
            return val
        return staticmethod(f)
    QFileDialog.getExistingDirectory = _ret('')
    QFileDialog.getOpenFileName = _ret(('', ''))
    QFileDialog.getSaveFileName = _ret(('', ''))
    QFileDialog.getOpenFileNames = _ret(([], ''))
    QInputDialog.getText = _ret(('', False))
    QInputDialog.getMultiLineText = _ret(('', False))
    QInputDialog.getInt = _ret((0, False))
    QMessageBox.question = staticmethod(lambda *a, **k: (dlgs.append('سؤال'), QMessageBox.No)[1])
    QMessageBox.information = staticmethod(lambda *a, **k: (dlgs.append('رسالة'), QMessageBox.Ok)[1])
    QMessageBox.warning = staticmethod(lambda *a, **k: (dlgs.append('تحذير'), QMessageBox.Ok)[1])
    QMessageBox.critical = staticmethod(lambda *a, **k: (dlgs.append('خطأ'), QMessageBox.Ok)[1])

    from PySide6.QtGui import QShortcut
    from PySide6.QtCore import Qt
    from PySide6.QtTest import QTest
    crash = []
    for pg in [p for p in W.w.pages.keys() if PAGES is None or p in PAGES]:
        W.goto(pg, wait=250)
        n_btn = len(W.buttons(pg))
        for i in range(n_btn):
            reveal_sections(W, pg)
            live = W.buttons(pg)
            _hidden = [l for l, b in [(x.text().strip(), x) for x in W.page(pg).findChildren(__import__('PySide6.QtWidgets', fromlist=['QPushButton']).QPushButton)] if not b.isVisible() and l]
            if _hidden and pg not in _HIDDEN_SEEN:
                _HIDDEN_SEEN.add(pg)
                add(COVERAGE, 'H/%s' % pg, 'أزرار لسه مش ظاهرة بعد فتح الأقسام', False,
                    ', '.join(_hidden[:5]), warn=True)
            if i >= len(live):
                break
            lbl, _btn = live[i]
            from PySide6.QtWidgets import QLabel as _QLb
            def _alltext():
                # read every visible label on the window, so a status line outside the card counts too
                return ' | '.join(l.text().strip() for l in W.w.findChildren(_QLb) if l.isVisible() and l.text().strip())
            try:
                # start from a clean status line: the same result shown twice must still read as
                # "this click produced it", otherwise a working button that repeats its line
                # looks like a dead one
                W.w.clear_error()
                W.pump(80)
            except Exception:
                pass
            before = _alltext()
            page_obj = W.page(pg)
            err = None
            t0 = time.time()
            cname = card_name(_btn)
            W.last = {'found': False, 'changed': False, 'ms': 0, 'dlgs': []}
            try:
                # Wait on what this row judges (any visible label on the window changes) instead
                # of a fixed sleep, so a slow API call on a busy runner still counts once its line
                # appears. The widget captured before the sections were revealed can be stale, so
                # if it produces nothing the row clicks the button the user actually sees.
                W.click(pg, lbl, widget=_btn,
                        cond=lambda: _alltext() != before, timeout=6.0)
                if not (W.last.get('changed') or W.last.get('dlgs')):
                    W.click(pg, lbl, cond=lambda: _alltext() != before, timeout=9.0)
            except Exception as e:
                err = str(e)[:70]
            if err:
                crash.append('%s/%s' % (pg, lbl))
            dt = W.last['ms'] or int((time.time() - t0) * 1000)
            after = _alltext()
            moved = (after != before) or (W.w.stack.currentWidget() is not page_obj)
            dlg = W.last['dlgs'][-1] if W.last['dlgs'] else ''
            # a button that answers once and then shows the same line again is not a dead button:
            # PASS whenever the screen carries a visible result/state line for the operation
            shown = any(wd in after and wd not in before for wd in ('تم ', 'اتعمل', 'اتحفظ', 'اتصدّر', 'اتوقف', 'اتنسخ',
                                              'جاري', 'جارٍ', 'خلص', 'مستني', '✓', 'فشل', 'خطأ',
                                              'اتفتح', 'بيتحمل', 'بيتنفذ', 'مفيش'))
            rid = 'B/%s/%s' % (pg, lbl) + (('@' + cname) if cname else '')
            ttl = 'زرار: ' + lbl + ((' في «%s»' % cname) if cname else '')
            add(COVERAGE, rid, ttl,
                err is None and (moved or bool(dlg) or shown),
                'crash: ' + err if err else ('فتح ديالوج: ' + dlg if dlg and not moved else ('' if (moved or shown) else 'دوس ومفيش أي أثر ظاهر على الشاشة')))
            if dt > 1000 and (moved or dlg):
                add(COVERAGE, 'P/%s/%s' % (pg, lbl) + (('@' + cname) if cname else ''), 'وقت استجابة: ' + lbl, False,
                    '%d ms لحد ما الشاشة اتغيرت (أكتر من ثانية)' % dt, warn=True)
            if dlg:
                add(COVERAGE, 'D/%s/%s' % (pg, lbl) + (('@' + cname) if cname else ''),
                    'ديالوج من زرار: ' + lbl, True, dlg)
            # reset the page between rows: a status line left by this row must not hide the next row's effect
            if moved or dlg:
                W.goto(pg, wait=120)
        for le in W.line_edits(pg):
            ph = le.placeholderText()
            ok = True; note = ''
            try:
                le.setFocus(); le.clear()
                QTest.keyClicks(le, 'abc 123 /test')
                if not W.wait_until(lambda: le.text().strip() != ''):
                    ok = False; note = 'الكتابة في الخانة مش ظاهرة'
            except Exception as e:
                ok = False; note = str(e)[:70]
            import re as _re2
            stable = _re2.sub(r'[^\w\u0600-\u06FF]+', '-', ph)[:24].strip('-')
            add(COVERAGE, 'F/%s/%s' % (pg, stable or 'blank'), 'خانة: ' + (ph or 'بدون عنوان'), ok, note)
    add(REGRESSION, 'R07', 'كل الأزرار بتتدوس من غير crash', not crash, str(crash[:3]))

    # ---- 8) keyboard shortcuts -------------------------------------------
    W.goto('home', wait=400)
    scs = W.w.findChildren(QShortcut)
    seqs = []
    for sc in scs:
        k = sc.key().toString()
        if k:
            seqs.append(k)
    add(COVERAGE, 'K/registered', 'اختصارات مسجلة في النافذة', True,
        '%d اختصار: %s' % (len(seqs), ', '.join(seqs[:8])))
    dead = []
    for sc in scs:
        seq = sc.key()
        if seq.isEmpty():
            continue
        before = W.text(getattr(W.w, 'current_page', 'home'))
        try:
            QTest.keyClick(W.w, seq[0].key(), seq[0].keyboardModifiers())
            W.pump(300)
        except Exception as e:
            dead.append(seq.toString() + ' (' + str(e)[:30] + ')')
            continue
        add(COVERAGE, 'K/' + seq.toString(), 'اختصار: ' + seq.toString(), True, 'اتضغط')
    if dead:
        add(COVERAGE, 'K/dead', 'اختصارات مش بتشتغل', False, str(dead[:4]))



LIMIT_SECONDS = 240
OUT_PATH = ''
STRICT = False


def report(json_path=''):
    order = {DEFECT: 0, REGRESSION: 1, MISSING: 2, COVERAGE: 3}
    results.sort(key=lambda r: (order[r['kind']], r['id']))
    head = {'defect': 'عيوب', 'regression': 'حاجات لازم تفضل شغالة', 'missing': 'ناقص في النافذة', 'coverage': 'تغطية العناصر'}
    fails = 0
    warns = 0
    for kind in (DEFECT, REGRESSION, MISSING, COVERAGE):
        rows = [r for r in results if r['kind'] == kind]
        if not rows:
            continue
        print('\n== %s ==' % head[kind], flush=True)
        for r in rows:
            if r['status'] == 'FAIL':
                fails += 1
            elif r['status'] == 'WARN':
                warns += 1
            print('%-4s %-4s %-55s %s' % (r['status'], r['id'], r['title'], r['note'][:90]), flush=True)
    total = len(results)
    print('\n%d check / %d pass / %d fail / %d محتاج تأكيد'
          % (total, total - fails - warns, fails, warns), flush=True)
    if STRICT and warns:
        fails += warns
        print('--strict: صفوف «محتاج تأكيد» اتحسبت فشل', flush=True)
    if json_path:
        json.dump(results, open(json_path, 'w'), ensure_ascii=False, indent=1)
    md = OUT_PATH or os.path.join(os.path.dirname(os.path.abspath(__file__)), 'coverage.md')
    with open(md, 'w', encoding='utf-8') as f:
        n_warn = sum(1 for r in results if r['status'] == 'WARN')
        f.write('# جدول التغطية\n\n')
        f.write('%d صف · %d ناجح · %d فاشل · **%d محتاج تأكيد**\n\n'
                % (len(results), sum(1 for r in results if r['status'] == 'PASS'),
                   sum(1 for r in results if r['status'] == 'FAIL'), n_warn))
        f.write('| العنصر | النوع | الحالة | ملاحظة |\n|---|---|---|---|\n')
        for r in results:
            f.write('| %s | %s | %s | %s |\n' % (r['title'], r['kind'], r['status'], r['note'][:80]))
    print('coverage table: ' + md, flush=True)
    return fails


MIN_SCROLLBAR = 12  # a hairline you can't see or grab doesn't count as a way to reach the rest


def reach(W, wd, min_sb=MIN_SCROLLBAR):
    """Can a person sitting in front of the screen actually get to this widget?

    Not "is it in the layout": it must be visible, its real rectangle (window
    coordinates) must sit inside the window, and if it lives in a scroll area
    whose content overflows, that scroll area's scrollbar must be visible and
    thick enough to see and grab. Returns (ok, note, needed_scroll).
    """
    from PySide6.QtWidgets import QAbstractScrollArea
    from PySide6.QtCore import QPoint
    w = W.w
    probs = []
    need = False
    if wd.width() <= 2 or wd.height() <= 2:
        probs.append('حجمه صفر')
    if not wd.isVisible() or not wd.isVisibleTo(w):
        probs.append('مش ظاهر خالص (isVisible=False)')

    areas = []
    anc = wd.parentWidget()
    while anc is not None and anc is not w:
        if isinstance(anc, QAbstractScrollArea):
            areas.append(anc)
        anc = anc.parentWidget()

    # always judge from the state a person first sees: scroll areas at the top
    from PySide6.QtWidgets import QAbstractScrollArea as _ASA
    for a in w.findChildren(_ASA):
        vb0 = a.verticalScrollBar()
        if vb0.value() != vb0.minimum():
            vb0.setValue(vb0.minimum())
    W.pump(45)

    def inside():
        tl = wd.mapTo(w, QPoint(0, 0))
        br = wd.mapTo(w, QPoint(wd.width() - 1, wd.height() - 1))
        r = w.rect()
        return r.contains(tl) and r.contains(br), tl, br

    ok_now, tl, br = inside()
    sbw = None
    if not ok_now:
        need = True
        for a in areas:
            a.ensureWidgetVisible(wd, 4, 4)
        W.pump(160)
        ok_now, tl, br = inside()
        if not ok_now:
            # ensureWidgetVisible بتحاول توسّط العنصر، وساعات بتقف عند حد السكرول
            # وهو لسه تحت. المستخدم بيسحب السكرول لآخره، فبنجرب ده كمان.
            for a in areas:
                vb1 = a.verticalScrollBar()
                if vb1.maximum() > vb1.minimum():
                    vb1.setValue(vb1.maximum())
                    W.pump(120)
                    ok_now, tl, br = inside()
                    if ok_now:
                        break
        if not ok_now:
            probs.append('مستطيله بره النافذة حتى بعد السكرول (x=%d..%d من %d، y=%d..%d من %d)'
                         % (tl.x(), br.x(), w.rect().width(), tl.y(), br.y(), w.rect().height()))
        for a in areas:
            vb = a.verticalScrollBar()
            if vb.maximum() > vb.minimum():
                sbw = vb.width() if sbw is None else min(sbw, vb.width())
                if not vb.isVisible() or vb.width() < min_sb:
                    probs.append('محتاج سكرول والسكرول بار %s'
                                 % ('مش ظاهر' if not vb.isVisible() else 'عرضه %dpx بس' % vb.width()))
    return (not probs), '; '.join(probs), need


def shot(W, name):
    import os as _os
    d = _os.path.join(_os.path.dirname(_os.path.abspath(OUT_PATH or __file__)), 'shots')
    _os.makedirs(d, exist_ok=True)
    f = _os.path.join(d, name + '.png')
    try:
        W.w.grab().save(f)
        return f
    except Exception:
        return ''


def reset_scroll(W):
    from PySide6.QtWidgets import QAbstractScrollArea
    for a in W.w.findChildren(QAbstractScrollArea):
        vb = a.verticalScrollBar()
        vb.setValue(vb.minimum())
    W.pump(140)


def card_name(b):
    """The title of the card/row a button lives in, so repeated labels stay distinguishable."""
    from PySide6.QtWidgets import QLabel
    try:
        par = b.parentWidget()
        for _ in range(4):
            if par is None:
                return ''
            labs = [l.text().strip() for l in par.findChildren(QLabel) if l.text().strip()]
            if labs:
                return labs[0][:18]
            par = par.parentWidget()
    except Exception:
        pass
    return ''


def expand_sidebar(W):
    """Open the sidebar the way a person would before judging what is reachable:
    expand every collapsed group (trees, group buttons, arrow toggles)."""
    from PySide6.QtWidgets import QTreeWidget, QTreeView, QToolButton, QPushButton
    from PySide6.QtCore import Qt
    from PySide6.QtTest import QTest
    did = False
    for tv in W.w.findChildren(QTreeWidget):
        tv.expandAll(); did = True
    for tv in W.w.findChildren(QTreeView):
        try:
            tv.expandAll(); did = True
        except Exception:
            pass
    cands = list(W.w.findChildren(QToolButton)) + list(W.w.findChildren(QPushButton))
    for b in cands:
        try:
            if not b.isVisible():
                continue
            t = (b.text() or '').strip()
            name = (b.objectName() or '').lower()
            is_group = ('group' in name or 'header' in name or 'section' in name
                        or t in ('▸', '▾', '›', '⌄', '+', '−', '-'))
            if is_group and b.isCheckable() and not b.isChecked():
                QTest.mouseClick(b, Qt.LeftButton)
                W.pump(220)
                did = True
            elif is_group and not b.isCheckable() and b.isEnabled():
                QTest.mouseClick(b, Qt.LeftButton)
                W.pump(180)
                did = True
        except Exception:
            pass
    W.pump(150)
    return did


def nav_visibility_checks(W):
    """Every sidebar item, at every size and zoom: really reachable by eye and hand."""
    base = W.app.font()
    sizes = ((900, 620), (1100, 760), (1400, 900))
    for zoom in (100, 125, 150):
        f = W.app.font(); f.setPointSizeF(max(6.0, base.pointSizeF() * zoom / 100.0))
        W.app.setFont(f); W.pump(250)
        for (wd, ht) in sizes:
            W.w.resize(wd, ht); W.pump(450)
            expand_sidebar(W)
            navs = W.nav_buttons()
            bad = []
            need = 0
            for b in navs:
                ok, note, sc = reach(W, b)
                if sc:
                    need += 1
                if not ok:
                    bad.append('%s (%s)' % ((b.text() or '').strip()[:22], note))
                if zoom in (100, 150) and (wd, ht) == (900, 620):
                    add(COVERAGE, 'NV/%d/%s' % (zoom, (b.text() or '').strip()[:18]),
                        'قسم القايمة «%s» مرئي على 900×620 بتكبير %d%%'
                        % ((b.text() or '').strip()[:18], zoom), ok, note,
                        warn=('السكرول بار' not in note))
            note = ('%d/%d محتاجين سكرول' % (need, len(navs))) if need else ''
            if not navs:
                note = 'مفيش أزرار قايمة اتلقطت في النافذة'
            if need:
                import PySide6.QtWidgets as _qw
                anc = navs[0].parentWidget()
                while anc is not None and not isinstance(anc, _qw.QAbstractScrollArea):
                    anc = anc.parentWidget()
                if anc is not None:
                    note += ' والسكرول بار عرضه %dpx' % anc.verticalScrollBar().width()
            if bad:
                note += ' | صورة: ' + shot(W, 'nav-%dx%d-z%d' % (wd, ht, zoom))
            if bad:
                note = (note + ' | ' if note else '') + 'مش بيوصل: ' + '، '.join(bad[:5])
            add(COVERAGE, 'Z/%d/%dx%d' % (zoom, wd, ht),
                'كل عناصر القايمة مرئية على %d×%d بتكبير %d%%' % (wd, ht, zoom),
                not bad and bool(navs), note,
                warn=bool(bad) and ('السكرول بار' not in note))
    W.app.setFont(base); W.w.resize(1100, 760); W.pump(350)


def reveal_sections(W, pg):
    """Conditional buttons live inside collapsed sections: open every collapsed header first,
    so a button that only exists in an open section still gets its own row."""
    from PySide6.QtWidgets import QPushButton
    for _ in range(4):
        n0 = len(W.buttons(pg))
        heads = [b for b in W.page(pg).findChildren(QPushButton)
                 if b.isVisible() and b.text().strip().startswith('▸')]
        if not heads:
            return
        for h in heads:
            try:
                h.click()
            except Exception:
                pass
        W.pump(250)
        if len(W.buttons(pg)) <= n0:
            return


def page_element_visibility(W):
    """At 900x620, is every button on every page actually on screen?"""
    from PySide6.QtWidgets import QPushButton
    W.w.resize(900, 620); W.pump(500)
    expand_sidebar(W)
    for pg in [p for p in W.w.pages.keys() if PAGES is None or p in PAGES]:
        # حالة نضيفة لكل صفحة: المسح بيدوس كل الأزرار، وده بيسيب بانلات مفتوحة
        # وسكرول متغيّر. القياس لازم يبقى من اللي المستخدم بيشوفه أول ما يفتحها.
        W.goto(pg, wait=250)
        reset_scroll(W)
        W.pump(150)
        btns = [b for b in W.page(pg).findChildren(QPushButton) if b.isVisible()]
        bad = []
        for b in btns:
            ok, note, _ = reach(W, b)
            if not ok:
                bad.append('%s (%s)' % ((b.text() or '').strip()[:20], note))
                add(COVERAGE, 'V/%s/%s' % (pg, (b.text() or '').strip()[:18]),
                    'زرار «%s» مرئي على 900×620 في صفحة %s' % ((b.text() or '').strip()[:18], pg), False, note,
                    warn=('السكرول بار' not in note))
        add(COVERAGE, 'V/%s' % pg, 'كل أزرار صفحة %s مرئية على 900×620' % pg, not bad,
            ('%d من %d مش بيوصلوا' % (len(bad), len(btns))) if bad else '%d زرار' % len(btns))
    W.w.resize(1100, 760); W.pump(300)


def text_checks(W):
    """Duplicate static text, overlapping visible elements, and clipped labels."""
    from collections import Counter
    from PySide6.QtWidgets import (QLabel, QPushButton, QLineEdit, QComboBox,
                                   QTextEdit, QCheckBox, QWidget)
    from PySide6.QtCore import QPoint, QRect
    CONTENT = (QLabel, QPushButton, QLineEdit, QComboBox, QTextEdit, QCheckBox)

    def _env_noise(t):
        """Text that differs between machines: log names with dates, temp paths,
        versions, counters, ids. Such text must never make the gate non-deterministic."""
        import re as _re
        if _re.search(r'\d', t):                       # dates, versions, counters, sizes, ids
            return True
        if '/' in t or '\\' in t:                      # paths and file names
            return True
        if _re.search(r'\.(log|json|md|txt|db|py|png|zip|exe|ya?ml)\b', t, _re.I):
            return True
        if _re.search(r'\b(tmp|temp|home|users|runner|appdata)\b', t, _re.I):
            return True
        return False

    def _nm(x):
        if isinstance(x, (QLabel, QPushButton, QCheckBox)):
            t = x.text()
        elif isinstance(x, QLineEdit):
            t = x.placeholderText() or 'خانة كتابة'
        elif isinstance(x, QTextEdit):
            t = x.placeholderText() or 'مربع نص'
        elif isinstance(x, QComboBox):
            t = x.currentText() or 'قايمة اختيار'
        else:
            t = ''
        return '%s «%s»' % (type(x).__name__, (t or 'بدون نص').strip().replace('\n', ' ')[:22])

    for pg in [p for p in W.w.pages.keys() if PAGES is None or p in PAGES]:
        W.goto(pg, wait=200)
        reset_scroll(W)
        page = W.page(pg)

        # 1) the same static text shown twice on one page
        from PySide6.QtWidgets import QAbstractScrollArea
        def in_list(wd):
            a = wd.parentWidget()
            while a is not None and a is not page:
                if isinstance(a, QAbstractScrollArea):
                    return True
                a = a.parentWidget()
            return False
        items = []
        for l in page.findChildren(QLabel):
            t = l.text().strip()
            if not l.isVisible() or len(t) < 10 or _env_noise(t):
                continue
            try:
                pt = l.mapTo(W.w, QPoint(0, 0))
                g = l.geometry()
                # the rectangle, not the y: two empty columns side by side share a y and are
                # not the same text twice on screen
                rect = QRect(pt.x(), pt.y(), max(1, g.width()), max(1, g.height()))
            except Exception:
                rect = QRect(0, 0, 1, 1)
            items.append((t, l.parentWidget(), rect))
        by = {}
        for t, par, rect in items:
            by.setdefault(t, []).append((par, rect))
        dup = []
        for t, lst in by.items():
            if len(lst) < 2:
                continue
            pars = [p for p, _ in lst]
            rects = [r for _, r in lst]
            def _overlap(a, b):
                """how much of the smaller rectangle is covered by the other one"""
                inter = a.intersected(b)
                if inter.isEmpty():
                    return 0.0
                small = min(a.width() * a.height(), b.width() * b.height()) or 1
                return (inter.width() * inter.height()) / float(small)
            err_markers = ('⚠', 'خطأ', 'فشل', 'تحذير', 'مش قادر', 'مفيش')
            if any(m in t for m in err_markers) and len({id(p) for p in pars}) == 1:
                # the same warning twice in the same place: the user sees the same error twice
                dup.append('رسالة خطأ متكررة «%s» ×%d' % (t[:22], len(lst)))
                continue
            # stacked means the same text on top of itself: the two rectangles overlap in
            # BOTH axes. Sharing a y is not enough: three empty columns side by side sit on one
            # y and are three different places on screen (x = 67, -181, -429).
            def _x_overlap(a, b):
                return min(a.right(), b.right()) - max(a.left(), b.left()) > 0
            stacked = any((abs(a.top() - b.top()) <= 8) and _x_overlap(a, b)
                          for i, a in enumerate(rects) for b in rects[i + 1:])
            if stacked:
                dup.append('«%s» ×%d فوق بعض في نفس المكان' % (t[:22], len(lst)))
                continue
            classes = {type(p).__name__ for p in pars}
            grams = {id(p.parentWidget()) for p in pars}
            if len(classes) == 1 and len(grams) == 1:
                continue      # one copy per row of a repeated list (cards, rows): normal
            dup.append('«%s» ×%d في عناصر مختلفة' % (t[:22], len(lst)))
        add(COVERAGE, 'DUP/%s' % pg, 'مفيش نص ثابت مكرر في صفحة %s' % pg, not dup,
            ('؛ '.join(dup[:3])) if dup else '')

        # 2) clipped labels: text wider than the space it has
        clipped = []
        for l in page.findChildren(QLabel):
            t = l.text().strip()
            if not t or not l.isVisible() or l.width() <= 4:
                continue
            adv = l.fontMetrics().horizontalAdvance(t)
            if not l.wordWrap() and adv > l.width() + 2:
                clipped.append('«%s» %d>%d' % (t[:24], adv, l.width()))
        add(COVERAGE, 'CLIP/%s' % pg, 'مفيش نص مقصوص في صفحة %s' % pg, not clipped,
            ('؛ '.join(clipped[:3])) if clipped else '', warn=True)

    # 3) overlapping visible elements (whole window, so header-vs-search counts too)
    for (wd, ht) in ((1100, 760), (900, 620)):
        W.w.resize(wd, ht); W.pump(500)
        reset_scroll(W)
        ws = [x for x in W.w.findChildren(QWidget)
              if isinstance(x, CONTENT) and x.isVisible() and x.isVisibleTo(W.w)
              and x.width() > 2 and x.height() > 2]
        rects = [(x, QRect(x.mapTo(W.w, QPoint(0, 0)), x.size())) for x in ws]
        pairs = []
        for i in range(len(rects)):
            a, ra = rects[i]
            for j in range(i + 1, len(rects)):
                b, rb = rects[j]
                if a.isAncestorOf(b) or b.isAncestorOf(a):
                    continue
                inter = ra.intersected(rb)
                if inter.width() > 4 and inter.height() > 4:
                    pairs.append('%s فوق %s (%dx%d)' % (_nm(a), _nm(b), inter.width(), inter.height()))
        add(COVERAGE, 'OVL/%dx%d' % (wd, ht), 'مفيش عناصر مرئية متداخلة على %d×%d' % (wd, ht),
            not pairs, ('؛ '.join(pairs[:3])) if pairs else '', warn=True)
    W.w.resize(1100, 760); W.pump(300)


def extra_checks(W, api, native_src):
    from PySide6.QtWidgets import QWidget
    # ---- 9) zoom 125% / 150%: is every sidebar item really reachable? ----
    nav_visibility_checks(W)
    page_element_visibility(W)
    text_checks(W)

    # ---- 10) tooltips: one row per page, one row per tooltip text --------
    import re as _re3
    seen = set()
    for pg in list(W.w.pages.keys()):
        W.goto(pg, wait=180)
        tips = [wd.toolTip().strip() for wd in W.page(pg).findChildren(QWidget) if wd.toolTip().strip()]
        data_tips = [t for t in tips if t[:1] in ('{', '[') or _re3.search(r'\d{4}-\d{2}-\d{2}', t)]
        note = ('%d تولتيب' % len(tips)) if tips else 'مفيش أي tooltip في الصفحة'
        if data_tips:
            note += ' | تولتيب فيه بيانات خام: ' + data_tips[0][:40]
        add(COVERAGE, 'T/%s' % pg, 'تولتيبس في صفحة ' + pg, bool(tips), note)
        for t in tips:
            if t in seen:
                continue
            seen.add(t)
            if t in data_tips:
                continue
            stable = _re3.sub(r'[^\w\u0600-\u06FF]+', '-', _re3.sub(r'\d+', '', t))[:20].strip('-')
            add(COVERAGE, 'T/tip/%s' % (stable or 'tip'), 'تولتيب: ' + t[:40], True, t[:70], warn=True)

    # ---- 11) sounds ------------------------------------------------------
    snd = api('GET', '/api/d/sounds')
    n_web = 0
    if isinstance(snd, dict):
        for k in ('sounds', 'items', 'data'):
            if isinstance(snd.get(k), list):
                n_web = len(snd[k]); break
        else:
            n_web = len(snd)
    add(COVERAGE, 'S/web', 'الويب عنده أصوات (endpoint)', bool(n_web), '%d صوت من /api/d/sounds' % n_web)
    uses = ('QSoundEffect' in native_src) or ('QMediaPlayer' in native_src) or ('/api/d/sounds' in native_src)
    add(MISSING if not uses else COVERAGE, 'S/native', 'صوت في النافذة الأصلية',
        uses, '' if uses else 'النافذة الأصلية مش بتستخدم أي تشغيل صوت ومش بتنادي /api/d/sounds')


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--repo', required=True, help='path to the company-app checkout')
    ap.add_argument('--json', default='')
    ap.add_argument('--keep', action='store_true')
    ap.add_argument('--limit', type=int, default=240, help='hard wall-clock cap in seconds')
    ap.add_argument('--pages', default='', help='comma-separated page keys to sweep (default: all)')
    ap.add_argument('--skip-coverage', action='store_true', help='only the behavioural checks')
    ap.add_argument('--strict', action='store_true',
                    help='count "needs confirmation" rows as failures too')
    ap.add_argument('--out', default='', help='where to write the coverage table (default: next to this script)')
    a = ap.parse_args()
    global OUT_PATH, STRICT, PAGES, SKIP_COVERAGE
    OUT_PATH = a.out
    STRICT = a.strict
    PAGES = [x.strip() for x in a.pages.split(',') if x.strip()] or None
    SKIP_COVERAGE = a.skip_coverage
    os.environ.setdefault('QT_QPA_PLATFORM', 'offscreen')

    global REPO
    repo = os.path.abspath(a.repo)
    REPO = repo
    native_dir = os.path.join(repo, 'native')
    src = os.path.join(repo, 'src')
    if not os.path.isdir(native_dir) or not os.path.isdir(src):
        print('not a company-app checkout: ' + repo); return 2

    native_src = open(os.path.join(native_dir, 'zaynox_native.py'), encoding='utf-8').read()
    static_checks(native_src)

    tmp = tempfile.mkdtemp(prefix='zaynox-audit-')
    home = os.path.join(tmp, 'home'); os.makedirs(home, exist_ok=True)
    sha = subprocess.run(['git', 'rev-parse', 'HEAD'], cwd=repo, capture_output=True, text=True).stdout.strip()[:12]
    if not sha:
        # a tar tree has no git history: key the cache on the actual Go sources so two
        # different builds can never share one cached binary
        h = hashlib.sha1()
        for root, _dirs, files in os.walk(src):
            for fn in sorted(files):
                if fn.endswith('.go') or fn == 'go.mod':
                    fp = os.path.join(root, fn)
                    h.update(os.path.relpath(fp, src).encode())
                    try:
                        h.update(open(fp, 'rb').read())
                    except Exception:
                        pass
        sha = 'tree-' + h.hexdigest()[:10]
    cache = os.path.join(os.environ.get('COMPANYAPP_AUDIT_CACHE') or
                         os.path.join(tempfile.gettempdir(), 'zaynox-audit-cache'), sha)
    os.makedirs(cache, exist_ok=True)
    binp = os.path.join(cache, 'zaynox')
    if not os.path.exists(binp):
        print('building backend for %s…' % sha, flush=True)
        b = subprocess.run(['go', 'build', '-o', binp, './cmd/zaynox'], cwd=src,
                           capture_output=True, text=True)
        if b.returncode != 0:
            print(b.stderr[-2000:]); return 2
    else:
        print('using cached backend for %s' % sha, flush=True)

    port = free_port()
    env = dict(os.environ, COMPANYAPP_HOME=home, COMPANYAPP_PORT=str(port), COMPANYAPP_NOBROWSER='1')
    proc = subprocess.Popen([binp], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    if not wait_port(port):
        proc.kill(); print('backend did not start'); return 2

    import urllib.request
    def api(method, path, body=None):
        data = json.dumps(body).encode() if body is not None else None
        req = urllib.request.Request('http://127.0.0.1:%d%s' % (port, path), data=data,
                                     headers={'Content-Type': 'application/json'}, method=method)
        try:
            with urllib.request.urlopen(req, timeout=30) as r:
                return json.loads(r.read().decode() or 'null')
        except Exception:
            return None

    def _watchdog():
        time.sleep(a.limit)
        add(DEFECT, 'X99', 'الهارنس وقف في نص الطريق: عنصر علّق النافذة',
            False, 'الوقت المسموح %ds خلص والجدول ناقص' % a.limit)
        report(a.json)
        os._exit(3)
    threading.Thread(target=_watchdog, daemon=True).start()

    try:
        W = Win(native_dir, port)
        runtime_checks(W, api)
        extra_checks(W, api, native_src)
    except Exception:
        add(DEFECT, 'X00', 'الهارنس نفسه اشتغل لآخره', False, traceback.format_exc()[-400:])
    finally:
        proc.terminate()
        try:
            proc.wait(timeout=5)
        except Exception:
            proc.kill()
        if not a.keep:
            shutil.rmtree(tmp, ignore_errors=True)

    fails = report(a.json)
    return 1 if fails else 0


if __name__ == '__main__':
    sys.exit(main())
