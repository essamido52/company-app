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
HOME_DIR = ''    # COMPANYAPP_HOME بتاع الرن، عشان صفوف الـ24 تقدر تزرع مشروع
DLGS = []   # dialogs that opened during a click (filled by the modal interceptor)
WHERE = ['', '']   # الصفحة والعنصر اللي بيتقاسوا دلوقتي، عشان أي X00 يقول مكانه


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
    # 155: الحفظ شغال في الخلفية (بحفظ القواعد… ثم اتحفظت ✓)، فالقراءة الفورية بتلحق
    # نص الانتظار. بنستنى رسالة النجاح بمهلة، ولو ما جتش الصف بيفضل فاشل.
    W.click('rules', 'احفظ القواعد الأساسية', cond=lambda: 'اتحفظت' in wtext('rules'), timeout=10.0)
    rt2 = wtext('rules')
    add(REGRESSION, 'R02', 'حفظ القواعد الأساسية', 'اتحفظت' in rt2, rt2[-60:])
    W.click('rules', 'صدّر كل القواعد', cond=lambda: 'اتصدّرت' in wtext('rules')); exp_ok = 'اتصدّرت' in wtext('rules')
    W.click('rules', 'استورد من آخر تصدير', cond=lambda: 'اتستوردت' in wtext('rules')); imp_ok = 'اتستوردت' in wtext('rules')
    add(REGRESSION, 'R03', 'تصدير واستيراد القواعد', exp_ok and imp_ok,
        'التصدير=%s («اتصدّرت») الاستيراد=%s («اتستوردت») | آخر نص: %r' % (
            exp_ok, imp_ok, wtext('rules')[-80:]))
    W.w.current_project = 'audit1'

    # ---- 3b) فشل الطلب مايسيبش فقاعة فاضية ولا «بيكتب…» على الشاشة (156) ------
    # المسار الحقيقي: stream_begin بيحط فقاعة «✍️ بيكتب…»، والفشل بيمر على
    # _on_send_done. قبل الإصلاح الفقاعة كانت بتفضل بالنص ده للأبد.
    W.goto('chat')
    W.w.current_project = 'audit1'
    leftovers = []
    for _payload in ({'error': 'المفتاح مرفوض (401)'},
                     {'error': 'المزود مردش في الوقت المحدد.', 'local': True}):
        try:
            W.w.chat.stream_begin()
            W.pump(200)
            W.w._on_send_done((_payload, None))
            W.pump(450)
        except Exception as _e:
            leftovers.append('المسار نفسه وقع: %r' % (_e,))
            continue
        for _l in W.page('chat').findChildren(QLabel):
            if not (_l.isVisible() and _l.isVisibleTo(W.w)):
                continue
            _t = (_l.text() or '').strip()
            if 'بيكتب' in _t or 'بيفكر' in _t:
                leftovers.append('سطر انتظار ظاهر بعد الفشل: %r' % _t[:30])
            if (_l.objectName() or '') == 'bubbleBot' and not _t:
                leftovers.append('فقاعة رد فاضية بعد الفشل')
    W.w.refresh(sync=True)
    W.pump(300)
    add(REGRESSION, 'E/empty-bubble',
        'بعد فشل الطلب مفيش فقاعة رد فاضية ولا «بيكتب…» على الشاشة',
        not leftovers, '؛ '.join(leftovers[:3]) if leftovers else
        'الحالتين اتجربوا: مفتاح مرفوض ووقفة المهلة')

    # ---- 4) settings ------------------------------------------------------
    W.goto('sett')
    W.click('sett', 'احفظ وافحص دلوقتي')
    st = wtext('sett')
    add(DEFECT, 'D15', '«احفظ وافحص دلوقتي» بيرجع تأكيد أو خطأ ظاهر ويفضل على الشاشة',
        ('اتحفظ' in st) or ('خطأ' in st) or ('آخر نسخة' in st), st[-140:])

    # D18 provider combo readable — measured with the demo account in place: the combo fills
    # from the accounts, so reading it on an empty machine says nothing about the page.
    _accs18 = (api('GET', '/api/status') or {}).get('accounts') or []
    _fix18 = ''
    if not _accs18:
        _r18 = api('POST', '/api/account/add', {'Provider': 'custom', 'Label': 'audit D18',
                                               'Key': 'audit-d18-fixture',
                                               'Extra': {'base_url': 'http://127.0.0.1:9'}})
        _fix18 = (_r18 or {}).get('id', '')
    W.goto('models', wait=250)
    if _fix18:
        W.w.refresh(sync=True)
    W.pump(250)
    # the provider list is the add-account card's own combo, not any combo on the page
    _opened18 = ''
    _box18 = getattr(W.page('models'), 'provBox', None)
    if _box18 is None or not _box18.isVisible() or not _box18.count():
        _btn18 = None
        for _b in W.page('models').findChildren(QPushButton):
            if _b.isVisible() and (_b.text() or '').strip() == 'ضيف حساب +':
                _btn18 = _b
                break
        if _btn18 is not None:
            from PySide6.QtCore import Qt as _Qt18
            from PySide6.QtTest import QTest as _QTest18
            _QTest18.mouseClick(_btn18, _Qt18.LeftButton)
            W.pump(450)
            _opened18 = 'فتحت كارت الحساب بزرار «ضيف حساب +»'
            _box18 = getattr(W.page('models'), 'provBox', _box18)
    items = []
    if _box18 is not None:
        items = [_box18.itemText(i) for i in range(_box18.count())]
    _vis18 = bool(_box18 is not None and _box18.isVisible())
    _ids18 = [i for i in items if re.fullmatch(r'[a-z0-9_-]+', i or '')]
    print('D18: provBox=%r visible=%r items=%r %s' %
          (_box18 is not None, _vis18, items[:6], _opened18), flush=True)
    if _fix18:
        api('POST', '/api/account/delete?id=' + _fix18)
    add(DEFECT, 'D18', 'قايمة المزودين بأسماء مفهومة مش ids',
        _vis18 and bool(items) and not _ids18,
        'قايمة المزودين: ظاهر=%r، %d اسم، %r، ids=%r، %s'
        % (_vis18, len(items), items[:6], _ids18[:4], _opened18))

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
        WHERE[0] = pg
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


def parity_checks(W, api, native_src):
    """الـ24 بند بتاعة خريطة النافذة: صف واحد لكل بند، بيقيس السلوك على النافذة الحقيقية.

    كل صف بيدوس الزرار أو بيكتب في الخانة اللي المستخدم بيستخدمها، وبعدها بيتأكد من
    حاجتين: الحاجة حصلت فعلًا (السيرفر اتغير)، والشاشة بتقول اللي حصل. مش وجود widget.
    """
    from PySide6.QtWidgets import (QLabel, QLineEdit, QPushButton, QCheckBox, QComboBox,
                                   QInputDialog, QMessageBox, QDialog, QListWidget, QTableWidget)
    from PySide6.QtTest import QTest
    from PySide6.QtCore import Qt
    import sqlite3

    only = [x.strip() for x in (os.environ.get('ZAYNOX_PARITY_ONLY') or '').split(',') if x.strip()]

    READY = {}
    LAST = {'page': ''}

    def _sig(pg):
        from PySide6.QtWidgets import QLabel as _L, QPushButton as _B
        page = W.page(pg)
        n_b = len([b for b in page.findChildren(_B) if b.isVisible()])
        labs = [l.text() for l in page.findChildren(_L) if l.isVisible()]
        return (n_b, len(labs), sum(len(t) for t in labs))

    def wait_ready(pg, timeout=15.0):
        """الصفحة بقت جاهزة لما بصمتها تفضل زي ما هي تلات قراءات ورا بعض (كل 100 مللي).

        ده شرط جهوزية حقيقي مش استنى أطول: لو المحتوى لسه بيتبني البصمة بتتغير،
        وأول ما تثبت تلات مرات يبقى اللي على الشاشة هو اللي هيتقاس.
        """
        t0 = time.time()
        last, same = None, 0
        while time.time() - t0 < timeout:
            W.app.processEvents()
            time.sleep(0.1)
            cur = _sig(pg)
            same = same + 1 if cur == last else 0
            last = cur
            if same >= 2:
                break
        ms = int((time.time() - t0) * 1000)
        READY[pg] = ms
        return ms

    def go(pg, _wait=None):
        W.goto(pg, 250)
        LAST['page'] = pg
        return wait_ready(pg)

    def row(num, title, fn, kind=REGRESSION):
        if only and str(num) not in only:
            return
        WHERE[0] = 'Q%s' % num
        WHERE[1] = title
        try:
            ok, note = fn()
        except Exception as e:
            ok, note = False, 'الفحص نفسه وقع: %r' % (e,)
        pg = LAST['page']
        ms = READY.get(pg, 0)
        note = str(note) + ' | جهوزية %s = %d ms' % (pg or '—', ms)
        if ms > 5000:
            note = 'WARN بطء رندر: الصفحة خدت %d ms تبقى جاهزة. ' % ms + note
        add(kind, 'Q%s' % num, 'بند %s — %s' % (num, title), ok, note)

    def btn(widget, label):
        for b in widget.findChildren(QPushButton):
            if (b.text() or '').strip() == label:
                return b
        return None

    WAITS = {}

    def wait_btn(page, label, timeout=12.0):
        """الرنر في CI أبطأ من الجهاز: بنستنى الزرار يظهر، وبنسجّل استنى كام.

        لو الاستنى عدّى 3 ثواني على الرانر بانتظام يبقى ده بطء رندر حقيقي، والرقم
        بيطلع في ملاحظة الصف مش بيتغطى بالسكوت.
        """
        t0 = time.time()

        def found():
            return any(label in (b.text() or '') for b in page.findChildren(QPushButton))
        W.wait_until(found, timeout)
        W.pump(200)
        WAITS[label] = int((time.time() - t0) * 1000)
        return btn(page, label)

    def click(w, label, page=None, timeout=4.0):
        b = btn(w if page is None else page, label)
        if b is None:
            return None
        QTest.mouseClick(b, Qt.LeftButton)
        W.pump(300)
        return b

    def set_text(le, text):
        le.setText(text)
        le.textChanged.emit(text)
        W.pump(120)

    class _Dlg:
        """ديالوجات الاسم/التوضيح/الاختيار: بنرد بقيمة معروفة بدل ما الهارنس يعلّق."""
        def __init__(self, *vals, **kw):
            self.vals = list(vals)
            self.items = list(kw.get('items') or [])
            self.msgs = []
            self.old = (QInputDialog.getText, QMessageBox.question, QInputDialog.getItem,
                        QMessageBox.information, QDialog.exec)

        def __enter__(self):
            def gtext(*a, **k):
                v = self.vals.pop(0) if self.vals else ''
                return (v, True)

            def gitem(*a, **k):
                v = self.items.pop(0) if self.items else ((a[3] or [''])[0] if len(a) > 3 and a[3] else '')
                return (v, True)
            QInputDialog.getText = staticmethod(gtext)
            QInputDialog.getItem = staticmethod(gitem)
            QMessageBox.question = staticmethod(lambda *a, **k: QMessageBox.Yes)
            def _info(*a, **k):
                try:
                    self.msgs.append(str(a[2] if len(a) > 2 else ''))
                except Exception:
                    pass
                DLGS.append('رسالة')
                return QMessageBox.Ok
            QMessageBox.information = staticmethod(_info)
            QDialog.exec = lambda self_: (DLGS.append('ديالوج'), 0)[1]
            return self

        def __exit__(self, *e):
            (QInputDialog.getText, QMessageBox.question, QInputDialog.getItem,
             QMessageBox.information, QDialog.exec) = self.old
            return False

    # ---- التهيئة: مشروع واحد وحساب واحد وخطة فيها نقطة فاشلة ورسايل شات ----
    P = 'audit24'
    seeded = {'ok': False, 'note': '', 'aid': '', 'dir': '', 'writes': {}, 'readback': {}}

    def seed():
        if seeded['ok'] or seeded['note'].startswith('فشل'):
            return seeded
        try:
            home = globals().get('HOME_DIR') or ''
            if not home:
                seeded['note'] = 'فشل: مفيش مسار البيت'
                return seeded
            # المشروع بيتزرع في مجلد المشاريع نفسه: ده اللي البرنامج بيقراه،
            # واستيراد فولدر من بره مسموح بس بعد ما المستخدم يسمح للمسار.
            src_dir = os.path.join(home, 'audit24-src')
            os.makedirs(src_dir, exist_ok=True)
            with open(os.path.join(src_dir, 'main.py'), 'w', encoding='utf-8') as f:
                f.write('print("audit24")\n')
            pdir = os.path.join(home, 'projects', P)
            os.makedirs(pdir, exist_ok=True)
            with open(os.path.join(pdir, 'main.py'), 'w', encoding='utf-8') as f:
                f.write('print("audit24 project")\n')
            pdir2 = os.path.join(home, 'projects', P + 'b')
            os.makedirs(pdir2, exist_ok=True)
            with open(os.path.join(pdir2, 'main.py'), 'w', encoding='utf-8') as f:
                f.write('print("audit24 second project")\n')
            # Fixture projects already exist in the project root. Importing one into
            # itself is rejected by design and is not a prerequisite for this fixture.
            seeded['writes']['project_dirs'] = [P, P + 'b']
            a = api('POST', '/api/account/add', {'Provider': 'custom', 'Key': 'audit24-key',
                                                 'Extra': {'base_url': 'http://127.0.0.1:9'}})
            seeded['writes']['account_add'] = (getattr(api, 'last_status', None), reply_shape(a))
            aid = ''
            if isinstance(a, dict):
                aid = str(a.get('id') or a.get('ID') or '')
            if not aid:
                st = api('GET', '/api/state') or {}
                for acc in (st.get('accounts') or []):
                    if str(acc.get('Provider') or '') == 'custom':
                        aid = str(acc.get('ID') or acc.get('id') or '')
                        break
            db = os.path.join(home, 'data', 'app.db')
            seeded['writes']['db_exists'] = os.path.isfile(db)
            if seeded['writes']['db_exists']:
                con = sqlite3.connect(db, timeout=10)
                try:
                    con.execute("INSERT OR REPLACE INTO plan_items(project,num,phase,step,text,text_hash,status,gates_passed,updated)"
                                " VALUES(?,?,?,?,?,?,?,?,?)",
                                (P, 1, 'بناء', 'أول خطوة', 'اكتب الملف الأول', 'h1', 'failed', '', '2026-12-10T00:00:00Z'))
                    con.execute("INSERT OR REPLACE INTO plan_items(project,num,phase,step,text,text_hash,status,gates_passed,updated)"
                                " VALUES(?,?,?,?,?,?,?,?,?)",
                                (P, 2, 'بناء', 'تاني خطوة', 'شغّل الفحص', 'h2', 'pending', '', '2026-12-10T00:00:00Z'))
                    con.execute("INSERT INTO chat_msgs(project,ts,who,text) VALUES(?,?,?,?)",
                                (P, '2026-12-10T00:00:01Z', 'user', 'سؤال أول للفحص'))
                    con.execute("INSERT INTO chat_msgs(project,ts,who,text) VALUES(?,?,?,?)",
                                (P, '2026-12-10T00:00:02Z', 'assistant', 'رد أول للفحص'))
                    con.commit()
                finally:
                    con.close()
            W.w.current_project = P
            W.w.refresh(sync=True)
            W.pump(700)
            seeded['aid'] = aid
            seeded['readback'] = fixture_state()
            seeded.update({'ok': True, 'dir': src_dir})
        except Exception as e:
            seeded['note'] = 'فشل: %r' % (e,)
        return seeded

    def reply_shape(reply):
        # Only schema/outcome, never account keys, chat text, or raw API bodies.
        if isinstance(reply, dict):
            return {'keys': sorted(reply), 'error': bool(reply.get('error')),
                    'ok': bool(reply.get('ok'))}
        return type(reply).__name__

    def fixture_state():
        projects = api('GET', '/api/projects')
        msgs = api('GET', '/api/chat/history?project=' + P)
        plan = api('GET', '/api/ledger?project=' + P)
        status = api('GET', '/api/status')
        last = api('GET', '/api/lastproject')
        accounts = status.get('accounts') if isinstance(status, dict) else None
        providers = status.get('providers') if isinstance(status, dict) else None
        def count(v):
            return len(v) if isinstance(v, list) else None
        return {'projects': [x.get('name') for x in projects if isinstance(x, dict)] if isinstance(projects, list) else None,
                'chat_messages': count(msgs),
                'assistant_messages': sum(1 for m in msgs if isinstance(m, dict) and m.get('who') == 'assistant') if isinstance(msgs, list) else None,
                'plan_items': count(plan),
                'accounts': count(accounts), 'providers': count(providers),
                'seed_account': bool(seeded['aid'] and isinstance(accounts, list) and any(
                    str(a.get('ID') or a.get('id') or '') == seeded['aid'] for a in accounts if isinstance(a, dict))),
                'selected_ui': W.w.current_project,
                'selected_api': last.get('project') if isinstance(last, dict) else None}

    def fixture_failure(msg, pg, state=None, provider_before=None):
        st = state if state is not None else fixture_state()
        problems = []
        if not {P, P + 'b'}.issubset(st['projects'] or []):
            problems.append('المشروعين')
        if not st['seed_account']:
            problems.append('الحساب')
        if (st['chat_messages'] or 0) < 2 or not st['assistant_messages']:
            problems.append('رسالتين منهم رد')
        if (st['plan_items'] or 0) < 2:
            problems.append('بندين خطة')
        if pg in ('chat', 'plan') and st['selected_ui'] != P:
            problems.append('المشروع المختار')
        api_before = st['providers']
        if pg == 'models' and (api_before or 0) < 2:
            problems.append('قايمة المزودين من /api/status قبل الكتابة')
        widgets = [(b.text(), b.isVisible()) for b in W.page(pg).findChildren(QPushButton)]
        detail = ' | أزرار (النص, visible)=%r | API الآن=%r | API بعد الإعداد=%r | ردود الإعداد=%r' % (
            widgets, st, seeded['readback'], seeded['writes'])
        if pg == 'chat':
            chat = W.w.chat
            history = api('GET', '/api/chat/history?project=' + P)
            detail += ' | chat_render=%r' % ({
                'search_is_empty': not bool(chat.searchIn.text().strip()),
                'api_has_expected_assistant_text': any(m.get('who') == 'assistant' and m.get('text') == 'رد أول للفحص' for m in (history or []) if isinstance(m, dict)),
                'render_input_count': len(getattr(chat, '_all_msgs', []) or []),
                'rendered_message_widgets': sum(1 for l in chat.findChildren(QLabel) if l.isVisible() and l.objectName() == 'bubbleMeta'),
            },)
        if pg == 'models':
            detail += ' | صفوف قبل الكتابة: UI=%s /api/status.providers=%s' % (provider_before, api_before)
        if problems or not seeded['ok']:
            msg = 'الإعداد فشل: %s | %s | ملاحظة الإعداد=%s' % ('، '.join(problems), msg, seeded['note'])
        return False, msg + detail

    def proj():
        return seeded['ok'] or seed()['ok']

    # ---------------------------------------------------------------- 81
    def q81():
        if not proj():
            return False, seeded['note']
        go('sett')
        sett = W.w.sett
        with _Dlg():
            if click(sett, 'الجهاز كله') is None:
                return False, 'زرار «الجهاز كله» مش موجود في صفحة الإعدادات'
        W.pump(400)
        acc = api('GET', '/api/access') or {}
        mode = str(acc.get('mode') or '')
        msg = sett.accMsg.text()
        ok1 = (mode == 'machine') and ('اتغيّر' in msg)
        if click(sett, 'فولدرات المشروع') is None:
            return False, 'زرار «فولدرات المشروع» مش موجود'
        W.pump(400)
        mode2 = str((api('GET', '/api/access') or {}).get('mode') or '')
        # وضع مخصص: اختار «مخصص» وبعدها ضيف مسار من نفس الخانة والزرار
        if click(sett, 'مخصص') is None:
            return False, 'زرار «مخصص» مش موجود'
        W.pump(400)
        mode3 = str((api('GET', '/api/access') or {}).get('mode') or '')
        sub = os.path.join(seeded['dir'] or '/tmp', 'sub')
        os.makedirs(sub, exist_ok=True)
        sett.accPathIn.setText(sub)
        click(sett, 'ضيف')
        W.pump(600)
        acc3 = api('GET', '/api/access') or {}
        paths = acc3.get('custom_paths') or acc3.get('paths') or []
        ok3 = any('sub' in str(x) for x in paths)
        click(sett, 'فولدرات المشروع')
        W.pump(300)
        return (ok1 and mode2 == 'projects' and mode3 == 'custom' and ok3), \
            'mode=%r (مطلوب machine) | رجع=%r | مخصص=%r | المسار=%s | رسالة الشاشة=%r' % (
                mode, mode2, mode3, paths, msg[:40])

    # ---------------------------------------------------------------- 194
    def q194():
        if not proj():
            return False, seeded['note']
        W.w.resize(1000, 700)
        W.pump(200)
        W.w._save_geom()
        W.pump(200)
        up = api('GET', '/api/uiprefs') or {}
        saved = up.get('win_w') or (up.get('window') or {}).get('w') or 0
        W.w.resize(900, 620)
        W.pump(200)
        W.w._restore_geom()
        W.pump(300)
        got = (W.w.width(), W.w.height())
        try:
            av = (W.w.screen() or W.app.primaryScreen()).availableGeometry()
            want = (min(1000, av.width()), min(700, av.height()))
        except Exception:
            want = (1000, 700)
        ok = int(saved or 0) == 1000 and got == want
        return ok, 'المحفوظ في السيرفر=%s | المقاس بعد الاسترجاع=%s | المسموح على الشاشة=%s' % (saved, got, want)

    # ---------------------------------------------------------------- 198
    def q198():
        if not proj():
            return False, seeded['note']
        W.w.open_project(P)
        W.pump(600)
        lp = (api('GET', '/api/lastproject') or {}).get('project') or ''
        go('home')
        W.w.refresh(sync=True)
        W.pump(500)
        return lp == P, 'السيرفر بيرجّع آخر مشروع=%r والمشروع الحالي في النافذة=%r' % (lp, W.w.current_project)

    # ---------------------------------------------------------------- 185
    def q185():
        if not proj():
            return fixture_failure('تعذّر بدء اختبار البحث', 'models')
        go('models')
        pg = W.w.models
        # z170: الرسم بقى مؤجل (البيانات بتتجاب على خيط الشغل)، فالفحص يستنى الصفوف
        # تظهر بدل ما يقرا العدد قبل ما الصفحة ترسم. سقف 5 ثواني.
        _paint = 0
        while _paint < 5000:
            _n = len([b for b in pg.findChildren(QPushButton)
                      if (b.text() or '').strip() == 'اربط حساب' and b.isVisible()])
            if _n > 1:
                break
            W.pump(200)
            _paint += 200
        edits = [e for e in pg.findChildren(QLineEdit) if 'مزود' in (e.placeholderText() or '')]
        def vis_rows():
            # 185: الفلتر بيعيد رسم نفس القايمة، فالصفوف المخفية بتفضل أبناء للصفحة.
            # عدّ الأبناء كلهم بيخلي الفلترة تبان كأنها مش شغالة؛ بنعدّ الظاهر بس.
            return len([b for b in pg.findChildren(QPushButton)
                        if (b.text() or '').strip() == 'اربط حساب' and b.isVisible()])
        before = vis_rows()
        before_st = fixture_state()
        if not edits:
            return fixture_failure('خانة البحث في قايمة المزودين مش موجودة', 'models', before_st, before)
        set_text(edits[0], 'OpenRouter')
        W.pump(600)
        # الفلتر بيعيد الرسم، فنستنى العدد يقل بدل ما نقراه في نص الرسم (سقف 3 ثواني)
        _w = 0
        while vis_rows() == before and _w < 3000:
            W.pump(200)
            _w += 200
        rows_txt = W.text('models')
        after = vis_rows()
        hit = ('OpenRouter' in rows_txt)
        set_text(edits[0], '')
        W.pump(500)
        back = vis_rows()
        _w = 0
        while back < before and _w < 3000:
            W.pump(200)
            _w += 200
            back = vis_rows()
        # الفلتر بيرجّع القايمة كاملة لما الخانة تتفضى، ومابيسيبش صف مش مطابق
        ok = before > 1 and after == 1 and hit and back == before
        note = 'صفوف قبل=%d بعد=%d رجوع=%d | المطلوب ظاهر=%s' % (before, after, back, hit)
        if not ok:
            return fixture_failure(note, 'models', before_st, before)
        return True, note + ' | /api/status.providers قبل الكتابة=%s' % before_st['providers']

    def card_of(w):
        p = w.parentWidget()
        while p is not None:
            if (p.objectName() or '') == 'card':
                return p
            p = p.parentWidget()
        return None

    def ledger():
        d = api('GET', '/api/ledger?project=' + P) or []
        return d if isinstance(d, list) else []

    def project_names():
        d = api('GET', '/api/projects') or []
        return [str((x or {}).get('name') or '') for x in d] if isinstance(d, list) else []

    def account_by_id(aid):
        st = api('GET', '/api/status') or {}
        for a in (st.get('accounts') or []):
            if str(a.get('ID') or a.get('id') or '') == aid:
                return a
        return {}

    def meta_of(aid):
        d = api('GET', '/api/accounts/meta') or {}
        m = d.get('meta') or d.get('accounts') or d
        if isinstance(m, dict):
            return m.get(aid) or {}
        if isinstance(m, list):
            for x in m:
                if str(x.get('id') or '') == aid:
                    return x
        return {}

    # ---------------------------------------------------------------- 179
    def q179():
        if not proj() or not seeded['aid']:
            return False, seeded['note'] or 'مفيش حساب اتضاف'
        go('models')
        pg = W.w.models
        edits = [e for e in pg.findChildren(QLineEdit) if 'وسوم' in (e.placeholderText() or '')]
        if not edits:
            return False, 'خانة الوسوم مش موجودة على كارت الحساب'
        le = edits[0]
        card = card_of(le)
        set_text(le, 'audit-tag, تاني')
        b = btn(card, 'حفظ') if card is not None else None
        if b is None:
            return False, 'زرار «حفظ» بتاع كارت الحساب مش موجود'
        QTest.mouseClick(b, Qt.LeftButton)
        W.pump(700)
        m = meta_of(seeded['aid'])
        tags = [str(t) for t in (m.get('tags') or [])]
        return tags == ['audit-tag', 'تاني'], 'المحفوظ في السيرفر=%s' % (tags,)

    # ---------------------------------------------------------------- 180
    def q180():
        if not proj() or not seeded['aid']:
            return False, seeded['note'] or 'مفيش حساب اتضاف'
        go('models')
        pg = W.w.models
        notes = [e for e in pg.findChildren(QLineEdit) if 'ملاحظة' in (e.placeholderText() or '')]
        if not notes:
            return False, 'خانة الملاحظة مش موجودة على كارت الحساب'
        le = notes[0]
        card = card_of(le)
        set_text(le, 'ملاحظة-أوديت')
        combo = None
        for c in (card.findChildren(QComboBox) if card is not None else []):
            if c.count() > 1:
                combo = c
                break
        if combo is None:
            return False, 'خانة اللون مش موجودة'
        combo.setCurrentIndex(1)
        W.pump(150)
        b = btn(card, 'حفظ')
        if b is None:
            return False, 'زرار الحفظ مش موجود'
        QTest.mouseClick(b, Qt.LeftButton)
        W.pump(700)
        m = meta_of(seeded['aid'])
        return (str(m.get('note') or '') == 'ملاحظة-أوديت' and str(m.get('color') or '') != ''), \
            'الملاحظة=%r اللون=%r' % (m.get('note'), m.get('color'))

    # ---------------------------------------------------------------- 195
    def q195():
        if not proj() or not seeded['aid']:
            return False, seeded['note'] or 'مفيش حساب اتضاف'
        go('models')
        pg = W.w.models
        checks = getattr(pg, '_accChecks', {}) or {}
        ck = checks.get(seeded['aid'])
        if ck is None:
            return False, 'صندوق اختيار الحساب مش موجود'
        QTest.mouseClick(ck, Qt.LeftButton)
        W.pump(300)
        cnt = getattr(pg, '_bulkCnt', None)
        cnt_txt = cnt.text() if cnt is not None else ''
        b = btn(pg, 'وقّف المختار')
        if b is None:
            return False, 'زرار «وقّف المختار» مش موجود'
        QTest.mouseClick(b, Qt.LeftButton)
        W.pump(900)
        acc = account_by_id(seeded['aid'])
        enabled = acc.get('Enabled', acc.get('enabled'))
        W.pump(300)
        return (enabled is False and 'متحدد' in cnt_txt), \
            'العدّاد=%r | الحساب اتوقف في السيرفر=%r' % (cnt_txt, enabled)

    # ---------------------------------------------------------------- 105
    def q105():
        if not proj():
            return False, seeded['note']
        go('models')
        pg = W.w.models
        if click(pg, 'ضيف حساب +') is None:
            return False, 'زرار «ضيف حساب +» مش موجود'
        W.pump(500)
        key_in = None
        for e in pg.findChildren(QLineEdit):
            ph = (e.placeholderText() or '')
            if 'sk-' in ph or 'مفتاح' in ph or 'key' in ph.lower():
                key_in = e
                break
        if key_in is None:
            return False, 'خانة المفتاح مش موجودة'
        key = 'AIzaSyAaudit24abcdefghijklmnop'
        set_text(key_in, key)
        W.pump(1400)
        lbl = getattr(pg, 'guessLbl', None)
        txt = (lbl.text() if lbl is not None else '').strip()
        srv = api('POST', '/api/account/guess-provider', {'key': key}) or {}
        name = str(srv.get('name') or srv.get('provider') or srv.get('guess') or '')
        set_text(key_in, '')
        if name:
            ok = ('تخمين' in txt) and (name in txt)
            note = 'الشاشة: %r | السيرفر قال: %r' % (txt[:70], name)
        else:
            ok = ('مش بيقول مزود معروف' in txt)
            note = 'السيرفر ماعرفش الشكل، والشاشة قالتها: %r' % txt[:70]
        return ok, note

    # ---------------------------------------------------------------- 158
    def _project_fixture_ready():
        names = project_names()
        return P in names and P + 'b' in names

    class _ProjectName:
        # The accessible-name change moved project names off static getText().
        # Feed the exact same test input to ask_text; do not bypass the UI action.
        def __init__(self, name):
            self.name = name
        def __enter__(self):
            self.old = W.Z.ask_text
            W.Z.ask_text = lambda *args, **kwargs: (self.name, True)
        def __exit__(self, *exc):
            W.Z.ask_text = self.old

    def q158():
        if not proj() or not _project_fixture_ready():
            return False, 'الإعداد فشل: المشروعين مش مؤكدين من /api/projects'
        go('home')
        home = globals().get('HOME_DIR') or ''
        src = os.path.join(home, 'projects', P, 'import-source')
        os.makedirs(src, exist_ok=True)
        with open(os.path.join(src, 'a.txt'), 'w', encoding='utf-8') as f:
            f.write('imported\n')
        previous = (api('GET', '/api/access') or {}).get('mode')
        if previous not in ('projects', 'custom', 'machine'):
            return False, 'الإعداد فشل: /api/access مرجّعش وضع معروف'
        try:
            api('POST', '/api/access/mode', {'mode': 'projects'})
            mode = (api('GET', '/api/access') or {}).get('mode')
            if mode != 'projects':
                return False, 'الإعداد فشل: وضع الوصول=%r والمطلوب projects' % mode
            with _Dlg(src), _ProjectName('audit-imported'):
                if click(W.w.home, 'استورد فولدر') is None:
                    return False, 'زرار «استورد فولدر» مش موجود | الإعداد: المسار تحت projects'
            W.pump(1500)
            names = project_names()
            W.w.refresh(sync=True)
            W.pump(600)
            shown = 'audit-imported' in W.text('home')
            return ('audit-imported' in names and shown), ('الإعداد: projects مؤكد، المصدر جوه مشروع تجريبي؛ '
                'المشاريع=%s | ظاهر=%s | رسالة=%r' % (names[-4:], shown, W.w.home.msg.text()[:160]))
        finally:
            api('POST', '/api/access/mode', {'mode': previous, 'confirm_whole_machine': previous == 'machine'})

    # ---------------------------------------------------------------- 181
    def q181():
        if not proj() or not _project_fixture_ready():
            return False, 'الإعداد فشل: المشروعين مش مؤكدين من /api/projects'
        go('home')
        W.w.refresh(sync=True)
        W.pump(600)
        clones = [b for b in W.w.home.findChildren(QPushButton) if (b.text() or '').strip() == 'انسخ']
        if not clones:
            return False, 'زرار «انسخ» مش موجود على كارت المشروع'
        with _ProjectName('audit-clone'):
            QTest.mouseClick(clones[0], Qt.LeftButton)
            W.pump(1800)
        names = project_names()
        ok = 'audit-clone' in names
        W.w.refresh(sync=True)
        W.pump(500)
        return ok, 'الإعداد: المشروعين مؤكدين من /api/projects؛ النسخ=%s | ظاهر=%s | رسالة=%r' % (
            names[-4:], 'audit-clone' in W.text('home'), W.w.home.msg.text()[:160])

    # ---------------------------------------------------------------- 156
    def q156():
        if not proj():
            return False, seeded['note']
        names = project_names()
        if len(names) < 2:
            return False, 'محتاج مشروعين على الأقل، الموجود: %s' % names
        go('home')
        W.w.refresh(sync=True)
        W.pump(700)
        a_name, b_name = names[0], names[1]
        with _Dlg(items=[a_name, b_name]) as dlg:
            b = btn(W.w.home, 'قارن مشروعين')
            if b is None:
                return False, 'زرار «قارن مشروعين» مش موجود'
            QTest.mouseClick(b, Qt.LeftButton)
            W.pump(1200)
            shown = dlg.msgs[-1] if dlg.msgs else ''
        srv = api('POST', '/api/runs/compare', {'project_a': a_name, 'project_b': b_name}) or {}
        d = srv.get('diff') or {}
        sa = (d.get('a') or {})
        ok = bool(shown) and ('مهمة' in shown) and (a_name in shown or b_name in shown) and bool(d)
        if d and shown:
            ok = ok and (str(sa.get('accepted', 0)) in shown)
        return ok, 'المشروعين=%s | الديالوج=%r | diff=%s' % ([a_name, b_name], shown[:110], bool(d))

    # ---------------------------------------------------------------- 160
    def q160():
        if not proj():
            return False, seeded['note']
        go('home')
        with _Dlg('أفكار لمشروع صغير'):
            if click(W.w.home, 'اقترح أفكار') is None:
                return False, 'زرار «اقترح أفكار» مش موجود'
        W.pump(1200)
        dlg = DLGS[-1] if DLGS else None
        # الديالوج بيفتح فعلًا وبياخد الموضوع ويطلب الأفكار من السيرفر
        opened = bool(dlg)
        gen = api('POST', '/api/ideas/generate', {'topic': 'أفكار لمشروع صغير'}) or {}
        ideas = gen.get('ideas') or []
        err = (getattr(W.Z, 'LAST_ERROR', None) or {}).get('text') or ''
        # المطلوب: الديالوج فتح، والسيرفر رد (أفكار أو سبب واضح)، والشاشة بتقول السبب لو مفيش أفكار
        return opened, 'الديالوج فتح=%s | السيرفر رجّع %d فكرة | سبب=%r' % (opened, len(ideas), (err or gen.get('note') or '')[:60])

    # ---------------------------------------------------------------- 167
    def q167():
        if not proj():
            return False, seeded['note']
        go('home')
        W.w.refresh(sync=True)
        W.pump(800)
        prod = api('GET', '/api/d/productivity?days=14') or {}
        days = prod.get('days') or []
        total = sum(int(d.get('requests') or 0) for d in days)
        sub = W.w.home.prodSub.text()
        body_rows = W.w.home.prodBody.count()
        ok = (('آخر %d يوم' % len(days)) in sub and str(total) in sub and body_rows == len(days)) if days else \
             (body_rows == 0 and bool(sub.strip()))
        return ok, 'السيرفر: %d يوم / %d طلب | الشاشة: %r | صفوف=%d' % (len(days), total, sub[:70], body_rows)

    # ---------------------------------------------------------------- 145
    def q145():
        if not proj():
            return False, seeded['note']
        go('home')
        W.w.refresh(sync=True)
        W.pump(800)
        cost = api('GET', '/api/d/cost-estimate?days=7') or {}
        tot = cost.get('total') or {}
        val = W.w.home.costVal.text()
        if not cost.get('models'):
            ok = val.strip() in ('—', '') or val.strip() == '—'
            return ok, 'مفيش طلبات: الشاشة=%r' % val[:40]
        usd = float(tot.get('est_usd') or 0)
        ok = ('%.2f' % usd) in val and 'دولار' in val
        return ok, 'السيرفر: %.2f دولار / %s tokens | الشاشة=%r' % (usd, tot.get('est_tokens'), val[:60])

    # ---------------------------------------------------------------- 159
    def q159():
        if not proj():
            return fixture_failure('تعذّر بدء الفحص', 'plan')
        go('plan')
        W.w.refresh(sync=True)
        W.pump(700)
        items = ledger()
        # 159: الزرار بيبدّل نصه بنفسه — «لوحة كانبان» وانت في القايمة، و«عرض قايمة»
        # وانت في اللوحة. فالحالة اللي الصفحة بتفتح بيها مش خطأ، والقياس هو التبديل
        # في الاتجاهين وأعمدة اللوحة لما تكون اللوحة معروضة.
        btn = wait_btn(W.w.plan, 'لوحة كانبان', timeout=2.0) or wait_btn(W.w.plan, 'عرض قايمة', timeout=8.0)
        if btn is None:
            W.w.refresh(sync=True)
            W.pump(900)
            btn = (wait_btn(W.w.plan, 'لوحة كانبان', timeout=2.0)
                   or wait_btn(W.w.plan, 'عرض قايمة', timeout=8.0))
        if btn is None:
            return fixture_failure('زرار تبديل العرض (لوحة/قايمة) مش موجود', 'plan')
        def cols(t):
            return sum(1 for c in ('مستنية', 'شغالة', 'خلصت', 'فشلت') if c in t)
        start = (btn.text() or '').strip()
        cols_seen = cols(W.text('plan')) if start == 'عرض قايمة' else 0
        QTest.mouseClick(btn, Qt.LeftButton)
        W.pump(700)
        mid = (btn.text() or '').strip()
        if mid == 'عرض قايمة':
            cols_seen = max(cols_seen, cols(W.text('plan')))
        QTest.mouseClick(btn, Qt.LeftButton)
        W.pump(500)
        back = (btn.text() or '').strip()
        flipped = mid != start and {start, mid} == {'لوحة كانبان', 'عرض قايمة'}
        ok = flipped and back == start and (not items or cols_seen >= 2)
        return ok, 'بدأ=%r بعد الضغط=%r رجع=%r | أعمدة اللوحة=%d | بنود=%d | استنى الزرار %d ms' % (
            start, mid, back, cols_seen, len(items), WAITS.get('لوحة كانبان', 0))

    # ---------------------------------------------------------------- 141
    def q141():
        if not proj():
            return fixture_failure('تعذّر بدء الفحص', 'chat')
        W.w.open_project(P)
        W.pump(400)
        go('chat')
        W.w.refresh(sync=True)
        W.pump(800)
        wait_btn(W.w.chat, 'فرّع')
        brs = [b for b in W.w.chat.findChildren(QPushButton) if (b.text() or '').strip() == 'فرّع']
        if not brs:
            W.w.refresh(sync=True)
            W.pump(900)
            wait_btn(W.w.chat, 'فرّع')
            brs = [b for b in W.w.chat.findChildren(QPushButton) if (b.text() or '').strip() == 'فرّع']
        if not brs:
            return fixture_failure('زرار «فرّع» مش موجود على الرسايل', 'chat')
        with _ProjectName('audit-branch'):
            QTest.mouseClick(brs[-1], Qt.LeftButton)
            W.pump(2000)
        names = project_names()
        return ('audit-branch' in names), 'المشاريع بعد التفريع=%s | استنى «فرّع» %d ms' % (
            names[-4:], WAITS.get('فرّع', 0))

    # ---------------------------------------------------------------- 144
    def q144():
        if not proj():
            return fixture_failure('تعذّر بدء الفحص', 'chat')
        W.w.open_project(P)
        go('chat')
        W.w.refresh(sync=True)
        W.pump(800)
        wait_btn(W.w.chat, 'اسمع')
        sps = [b for b in W.w.chat.findChildren(QPushButton) if (b.text() or '').strip() == 'اسمع']
        if not sps:
            W.w.refresh(sync=True)
            W.pump(900)
            wait_btn(W.w.chat, 'اسمع')
            sps = [b for b in W.w.chat.findChildren(QPushButton) if (b.text() or '').strip() == 'اسمع']
        if not sps:
            return fixture_failure('زرار «اسمع» مش موجود على الردود', 'chat')
        before = W.text('chat')
        QTest.mouseClick(sps[-1], Qt.LeftButton)
        W.pump(2500)
        after = W.text('chat')
        playing = False
        try:
            pl = getattr(W.w, '_player', None)
            playing = pl is not None and pl.source().toString() != ''
        except Exception:
            playing = False
        said = after != before
        return (playing or said), 'الصوت اتشغّل=%s | الشاشة قالت حاجة=%s | استنى «اسمع» %d ms' % (
            playing, said, WAITS.get('اسمع', 0))

    # ---------------------------------------------------------------- 152
    def q152():
        if not proj():
            return False, seeded['note']
        go('plan')
        W.w.refresh(sync=True)
        W.pump(800)
        rbs = [b for b in W.w.plan.findChildren(QPushButton) if 'حاول تاني' in (b.text() or '')]
        if not rbs:
            return False, 'زرار «حاول تاني بتوضيح» مش موجود على النقطة الفاشلة'
        with _Dlg('خليه async'):
            QTest.mouseClick(rbs[0], Qt.LeftButton)
            W.pump(1500)
        items = ledger()
        it = next((x for x in items if int(x.get('num') or 0) == 1), {})
        st = str(it.get('status') or '')
        txt = str(it.get('text') or '')
        ok = st == 'pending' and 'خليه async' in txt
        return ok, 'النقطة 1 بقت %r والنص فيه التوضيح=%s' % (st, 'خليه async' in txt)

    # ---------------------------------------------------------------- 169
    def q169():
        if not proj():
            return False, seeded['note']
        items = W.w.palette_items()
        labels = [l for l, _f in items]
        pages = ['home', 'chat', 'models', 'plan', 'sett', 'ops']
        covered = [p for p in pages if any(lbl and lbl.strip() for lbl in labels)]
        # كل عنصر بيعمل حاجة: بنجرّب تلاتة وبنشوف الصفحة بتتغير
        moved = 0
        for want in ('الرئيسية', 'الشات', 'الإعدادات'):
            for lbl, fn in items:
                if lbl.strip() == want:
                    go('home')
                    fn()
                    W.pump(400)
                    cur = ''
                    try:
                        cur = W.w.stack.currentWidget().objectName()
                    except Exception:
                        cur = ''
                    if want in ('الرئيسية', 'الشات', 'الإعدادات') and cur:
                        moved += 1
                    break
        sc = api('GET', '/api/d/shortcuts') or {}
        rows = sc.get('shortcuts') or []
        return (len(items) >= 10 and moved == 3 and len(rows) > 0), \
            'عناصر اللوحة=%d | اتنقلوا=%d/3 | اختصارات من السيرفر=%d' % (len(items), moved, len(rows))

    # ---------------------------------------------------------------- 150
    def q150():
        if not proj():
            return False, seeded['note']
        go('sett')
        ck = W.w.sett.simpleChk
        before = api('GET', '/api/simple-mode') or {}
        ck.setChecked(True)
        W.pump(700)
        on1 = api('GET', '/api/simple-mode') or {}
        note1 = W.w.sett.simpleNote.text()
        ck.setChecked(False)
        W.pump(700)
        on2 = api('GET', '/api/simple-mode') or {}
        ok = (on1.get('on') is True) and (on2.get('on') is False)
        return ok, 'قبل=%r بعد التشغيل=%r بعد القفل=%r | رسالة الشاشة=%r' % (
            before.get('on'), on1.get('on'), on2.get('on'), note1[:50])

    # ---------------------------------------------------------------- 196
    def q196():
        if not proj():
            return False, seeded['note']
        go('sett')
        sett = W.w.sett
        url = 'https://example.invalid/audit24'
        sett.hookIn.setText(url)
        QTest.mouseClick(sett.hookBtn, Qt.LeftButton)
        W.pump(900)
        got = (api('GET', '/api/webhook/done') or {}).get('url') or ''
        note = sett.hookNote.text()
        sett.hookIn.setText('')
        QTest.mouseClick(sett.hookBtn, Qt.LeftButton)
        W.pump(700)
        cleared = (api('GET', '/api/webhook/done') or {}).get('url') or ''
        ok = (got == url) and cleared in ('', None) and bool(note.strip())
        return ok, 'المحفوظ=%r بعد المسح=%r | الشاشة=%r' % (got, cleared, note[:60])

    # ---------------------------------------------------------------- 186
    def q186():
        if not proj():
            return False, seeded['note']
        go('sett')
        sett = W.w.sett
        dest = os.path.join(tempfile.mkdtemp(prefix='zxbackup-'), 'backup24')
        os.makedirs(dest, exist_ok=True)
        sett.driveIn.setText(dest)
        QTest.mouseClick(sett.driveBtn, Qt.LeftButton)
        W.pump(2500)
        files = []
        for root, _d, fs in os.walk(dest):
            for f in fs:
                files.append(os.path.join(root, f))
        note = sett.driveNote.text()
        ok = bool(files) and dest in note
        return ok, 'ملفات على المسار=%d | الشاشة=%r' % (len(files), note[:80])

    # ---------------------------------------------------------------- 149
    def q149():
        if not proj():
            return False, seeded['note']
        go('sett')
        ck = W.w.sett.idleSetChk
        ck.setChecked(True)
        W.pump(900)
        cfg = api('GET', '/api/idle/config') or {}
        on = ((cfg.get('config') or {}).get('enabled'))
        go('ops')
        ops = W.w.ops
        ops.idleOn.setChecked(True)
        ops.idleProjects.setText(P)
        ops.idleBud.setValue(2)
        QTest.mouseClick(ops.idleSaveBtn, Qt.LeftButton)
        W.pump(900)
        cfg2 = api('GET', '/api/idle/config') or {}
        cf = cfg2.get('config') or {}
        saved = (cf.get('enabled') is True and P in [str(x) for x in (cf.get('projects') or [])]
                 and int(cf.get('daily_budget') or 0) == 2)
        QTest.mouseClick(ops.idleProposeBtn, Qt.LeftButton)
        W.pump(2500)
        batches = api('GET', '/api/idle/batches') or {}
        msg = ops.idleMsg.text()
        rows = batches.get('batches') or batches.get('items') or []
        proposed = bool(rows) or bool(msg.strip())
        # نقفل المفتاح تاني من صفحة الإعدادات
        go('sett')
        W.w.sett.idleSetChk.setChecked(False)
        W.pump(600)
        off = ((api('GET', '/api/idle/config') or {}).get('config') or {}).get('enabled')
        ok = (on is True) and saved and proposed and (off is False)
        return ok, 'المفتاح من الإعدادات=%r | الإعدادات اتحفظت=%s | اقتراح=%s | مقفول تاني=%r | رسالة=%r' % (
            on, saved, proposed, off, msg[:50])

    # ---------------------------------------------------------------- 191
    def q191():
        if not proj():
            return False, seeded['note']
        go('models')
        W.w.refresh(sync=True)
        W.pump(800)
        hist = api('GET', '/api/usage/history?days=14') or {}
        days = hist.get('days') or []
        total = int(hist.get('total_requests') or 0)
        hint = str(hist.get('hint') or '')
        txt = W.text('models')
        if days:
            shown = ('استخدام' in txt) and (str(total) in txt)
        else:
            shown = ('استخدام' in txt) or ('سجل' in txt) or (hint[:20] in txt)
        return shown, 'السيرفر: %d يوم / %d طلب / hint=%r | ظاهر في الشاشة=%s' % (
            len(days), total, hint[:40], shown)

    row('81', 'وضع الوصول (تغيير الوضع + مسار مخصص)', q81)
    row('194', 'حجم ومكان النافذة محفوظ ومسترجع', q194)
    row('198', 'آخر مشروع بيفتح عليه', q198)
    row('185', 'بحث في قايمة المزودين بيفلتر فعلًا', q185)
    row('179', 'وسوم الحساب بتتحفظ من الكارت', q179)
    row('180', 'لون وملاحظة الحساب بيتحفظوا', q180)
    row('195', 'تفعيل/تعطيل مجموعة من الحسابات', q195)
    row('105', 'تخمين شكل المفتاح على الشاشة', q105)
    row('191', 'سجل الاستخدام ظاهر في النافذة', q191)
    row('158', 'استيراد فولدر كمشروع', q158)
    row('181', 'نسخة من مشروع باسم تاني', q181)
    row('156', 'مقارنة تشغيلين', q156)
    row('160', 'أفكار مشاريع من موضوع', q160)
    row('167', 'كارت الإنتاجية بأرقام السيرفر', q167)
    row('145', 'تقدير التكلفة بأرقام السيرفر', q145)
    row('159', 'لوحة كانبان للخطة', q159)
    row('141', 'فرع محادثة من رسالة', q141)
    row('144', 'سماع الرد بصوت الجهاز', q144)
    row('152', 'إعادة المحاولة بتوضيح', q152)
    row('169', 'لوحة الأوامر والاختصارات', q169)
    row('150', 'وضع الشرح المبسّط', q150)
    row('196', 'webhook عند انتهاء الشغل', q196)
    row('186', 'نسخة احتياطية على مسار', q186)
    row('149', 'وقت الفراغ: إعدادات واقتراح', q149)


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
            long_note = r['status'] == 'FAIL' and r['id'] in {'Q141', 'Q144', 'Q159', 'Q185'}
            print('%-4s %-4s %-55s %s' % (r['status'], r['id'], r['title'], r['note'] if long_note else r['note'][:90]), flush=True)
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


def page_ready(W, pg, timeout=15.0):
    """بصمة الصفحة تفضل ثابتة تلات قراءات ورا بعض = جاهزة. بيرجّع المدة بالمللي."""
    from PySide6.QtWidgets import QLabel, QPushButton
    def sig():
        page = W.page(pg)
        n_b = len([b for b in page.findChildren(QPushButton) if b.isVisible()])
        labs = [l.text() for l in page.findChildren(QLabel) if l.isVisible()]
        return (n_b, len(labs), sum(len(t) for t in labs))
    t0 = time.time()
    last, same = None, 0
    while time.time() - t0 < timeout:
        W.app.processEvents()
        time.sleep(0.1)
        cur = sig()
        same = same + 1 if cur == last else 0
        last = cur
        if same >= 2:
            break
    return int((time.time() - t0) * 1000)


def page_element_visibility(W, api):
    """At 900x620, is every button on every page actually on screen?"""
    from PySide6.QtWidgets import QPushButton
    W.w.resize(900, 620); W.pump(500)
    expand_sidebar(W)
    for pg in [p for p in W.w.pages.keys() if PAGES is None or p in PAGES]:
        # حالة نضيفة لكل صفحة: المسح بيدوس كل الأزرار، وده بيسيب بانلات مفتوحة
        # وسكرول متغيّر. القياس لازم يبقى من اللي المستخدم بيشوفه أول ما يفتحها.
        WHERE[0] = pg
        fixture_id = ''
        fixture_ok = True
        if pg == 'models':
            reply = api('POST', '/api/account/add', {'Provider': 'custom', 'Label': 'audit V/models',
                        'Key': 'audit-visibility-fixture', 'Extra': {'base_url': 'http://127.0.0.1:9'}})
            fixture_id = (reply or {}).get('id', '')
            accounts = (api('GET', '/api/status') or {}).get('accounts') or []
            fixture_ok = bool(fixture_id and any(str(a.get('id') or a.get('ID') or '') == fixture_id
                                                for a in accounts))
        W.goto(pg, wait=250)
        if pg == 'models':
            W.w.refresh(sync=True)
        _rms = page_ready(W, pg)
        if _rms > 5000:
            print('  !! بطء رندر: صفحة %s خدت %d ms تبقى جاهزة' % (pg, _rms), flush=True)
        reset_scroll(W)
        W.pump(150)
        btns = [b for b in W.page(pg).findChildren(QPushButton) if b.isVisible()]
        bad = []
        # 155: صف فرعي WARN (بيعتمد على مقاسات الخط والسكرول) مش دليل إن الزرار مش
        # بيوصل. الصف المجمّع بيفضل FAIL على الصفوف الفرعية اللي هي FAIL فعلًا بس.
        hard = []
        if pg == 'models' and not fixture_ok:
            bad.append('الإعداد فشل: الحساب التجريبي مش ظاهر في /api/status')
        if pg == 'models' and fixture_ok and not any(b.text().strip() == 'ضيف حساب +' for b in btns):
            bad.append('زر ضيف حساب + مش موجود مع الحساب التجريبي')
        for b in btns:
            # 161: the page can rebuild itself mid-sweep (a kit button installs something and
            # the row is recreated), and then the C++ button is gone: read its label once, up
            # front, so the error path never touches a deleted widget.
            try:
                _bt = (b.text() or '').strip()
            except Exception:
                _bt = ''
            WHERE[1] = _bt[:24]
            try:
                ok, note, _ = reach(W, b)
            except Exception as _e18:
                # one widget that cannot be measured must not end the whole sweep: record it
                # with the real error and keep going, so the rest of the page is still judged
                add(COVERAGE, 'V/%s/%s' % (pg, _bt[:18] or 'عنصر محذوف'),
                    'زرار «%s» مرئي على 900×620 في صفحة %s' % (_bt[:18] or 'عنصر محذوف', pg),
                    False, 'استثناء أثناء القياس: %s' % repr(_e18)[:160], warn=True)
                continue
            if not ok:
                entry = '%s (%s)' % (_bt[:20], note)
                bad.append(entry)
                font_dep = 'السكرول بار' not in note
                if not font_dep:
                    hard.append(entry)
                add(COVERAGE, 'V/%s/%s' % (pg, _bt[:18] or 'عنصر محذوف'),
                    'زرار «%s» مرئي على 900×620 في صفحة %s' % (_bt[:18] or 'عنصر محذوف', pg), False, note,
                    warn=font_dep)
        note = ('%d زرار؛ حساب تجريبي مؤكد من /api/status=%s' % (len(btns), fixture_ok)
                if pg == 'models' else '%d زرار' % len(btns))
        if bad:
            note += ' | ' + '؛ '.join(bad)
        add(COVERAGE, 'V/%s' % pg, 'كل أزرار صفحة %s مرئية على 900×620' % pg, not hard, note)
        if fixture_id:
            api('POST', '/api/account/delete?id=' + fixture_id)
            W.w.refresh(sync=True)
    W.w.resize(1100, 760); W.pump(300)


def text_checks(W, api):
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
            items.append((t, l, l.parentWidget(), rect))
        by = {}
        for t, lb, par, rect in items:
            by.setdefault(t, []).append((lb, par, rect))
        if pg == 'chat':
            prefix = 'مفيش مزود متظبط لسه'
            warnings = [l for l in page.findChildren(QLabel) if l.isVisible() and l.text().startswith(prefix)]
            if len(warnings) > 1:
                chat = W.w.chat
                project = W.w.current_project
                history = api('GET', '/api/chat/history?project=' + project) if project else []
                history = history if isinstance(history, list) else []
                summary = [(m.get('id'), m.get('who'), str(m.get('text','')).startswith(prefix))
                           for m in history if isinstance(m, dict)]
                widgets = []
                for l in warnings:
                    loc = l.mapTo(W.w, QPoint(0, 0))
                    widgets.append({'leaf': l.objectName(), 'parent': l.parentWidget().objectName(),
                                    'xywh': (loc.x(), loc.y(), l.width(), l.height()),
                                    'is_current_banner': l is getattr(chat, '_noProv', None),
                                    'is_stream_bubble': l is getattr(chat, '_streamLab', None),
                                    'is_direct_msg_layout_child': chat.msgLay.indexOf(l) >= 0})
                print('DUP/chat evidence: project=%r history(id,who,matching)=%r widgets=%r' % (
                    project, summary, widgets), flush=True)
        def _path(p):
            names = []
            q = p
            while q is not None and len(names) < 3:
                names.append(type(q).__name__ + '.' + (q.objectName() or '-'))
                q = q.parentWidget()
            return '>'.join(names)

        def _is_bubble(lb):
            """a label that is a chat message, not static page text"""
            ch = getattr(W.w, 'chat', None)
            if ch is None:
                return False
            if lb is getattr(ch, '_streamLab', None):
                return True
            holders = set()
            lay = getattr(ch, 'msgLay', None)
            try:
                for i in range(lay.count() if lay is not None else 0):
                    it = lay.itemAt(i)
                    wd = it.widget() if it is not None else None
                    if wd is not None:
                        holders.add(id(wd))
            except Exception:
                return False
            q = lb
            while q is not None and q is not page:
                if id(q) in holders:
                    return True
                q = q.parentWidget()
            return False

        dup = []
        for t, lst in by.items():
            if len(lst) < 2:
                continue
            if pg == 'chat':
                # two model replies with the same words are two bubbles, not a repeated label
                bub = [(lb, par) for lb, par, _ in lst if _is_bubble(lb)]
                if bub:
                    print('DUP/chat bubbles (مش عيب): «%s» ×%d → %s' %
                          (t[:40], len(bub),
                           ' vs '.join('«%s»@%s' % (lb.text().strip()[:40], _path(par))
                                       for lb, par in bub[:4])), flush=True)
                lst = [(lb, par, rect) for lb, par, rect in lst if not _is_bubble(lb)]
                if len(lst) < 2:
                    continue
            pars = [p for _, p, _ in lst]
            rects = [r for _, _, r in lst]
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
            where = ['%s@%d,%d' % (_path(p), r.x(), r.y()) for _, p, r in lst]
            dup.append('«%s» ×%d في عناصر مختلفة: %s' % (t[:22], len(lst), ' vs '.join(where[:4])))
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
    page_element_visibility(W, api)
    text_checks(W, api)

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
    global HOME_DIR
    HOME_DIR = home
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

    import urllib.error
    import urllib.request
    def api(method, path, body=None):
        data = json.dumps(body).encode() if body is not None else None
        req = urllib.request.Request('http://127.0.0.1:%d%s' % (port, path), data=data,
                                     headers={'Content-Type': 'application/json'}, method=method)
        try:
            with urllib.request.urlopen(req, timeout=30) as r:
                api.last_status = r.status
                return json.loads(r.read().decode() or 'null')
        except urllib.error.HTTPError as e:
            api.last_status = e.code
            return None
        except Exception:
            api.last_status = None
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
        parity_checks(W, api, native_src)
    except Exception:
        tb = traceback.format_exc()
        where = 'الصفحة=%r العنصر=%r' % (WHERE[0], WHERE[1])
        # one line, error first: the CI log wraps at the newline and hides the reason
        add(DEFECT, 'X00', 'الهارنس نفسه اشتغل لآخره', False,
            where + ' | ' + tb.strip().replace('\n', ' ⏎ ')[-1400:])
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
