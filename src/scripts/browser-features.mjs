// Real-browser checks of page features that were only grep-tested before (coverage map, section "grep not browser").
// Usage: node browser-features.mjs <base-url> <home-dir> <out-dir> [e2e-results.json]
// Model calls are never made: /api/quick-ask, /api/chat/send and /api/chat/edit are answered by the test
// itself, and chat history / plan rows / LAN address are supplied through route interception, so those
// checks prove the page code (render, buttons, request bodies), not the backend behind it.
// The backend routes behind the others (ratings, simple mode, idle config, key guess, account cap,
// forgotten hints, error analysis, provider list) are the app's real ones.
import { chromium } from 'playwright-core';
import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';

const [base, home, out, mergeInto] = process.argv.slice(2);
if (!base || !home || !out) { console.error('usage: browser-features.mjs <base-url> <home-dir> <out-dir> [e2e.json]'); process.exit(2); }
fs.mkdirSync(out, { recursive: true });
const report = { base, checks: [] };
let failed = 0;
function check(id, ok, detail) { report.checks.push({ id, ok: !!ok, detail }); console.log(`${ok ? 'PASS' : 'FAIL'} ${id}: ${detail}`); if (!ok) failed++; }

const BUDGET_MS = Number(process.env.ZX_BROWSER_BUDGET_MS || 100000);
let phase = 'start', browser = null, gaveUp = false;
const MARKER = 'zx-browser-feat-' + process.pid + '-' + Date.now();
function reap() {
  try {
    if (process.platform === 'win32') {
      spawnSync('powershell', ['-NoProfile', '-NonInteractive', '-Command', `Get-CimInstance Win32_Process | Where-Object { $_.CommandLine -like '*${MARKER}*' } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force }`], { timeout: 20000, windowsHide: true });
    } else {
      const r = spawnSync('pgrep', ['-f', MARKER], { encoding: 'utf8', timeout: 10000 });
      for (const x of (r.stdout || '').split('\n')) { const pid = parseInt(x, 10); if (pid && pid !== process.pid) { try { process.kill(pid, 'SIGKILL'); } catch {} } }
    }
  } catch {}
}
function finish(code) {
  try { fs.writeFileSync(path.join(out, 'browser-features.json'), JSON.stringify(report, null, 2)); } catch {}
  if (mergeInto) {
    try {
      const doc = fs.existsSync(mergeInto) ? JSON.parse(fs.readFileSync(mergeInto, 'utf8')) : { os: process.platform === 'win32' ? 'windows' : process.platform, results: [] };
      doc.results = (doc.results || []).filter((r) => r.id !== 'B23-browser-features');
      doc.results.push({ id: 'B23-browser-features', pass: failed === 0 && !gaveUp && report.checks.length >= 28, detail: `${report.checks.filter((c) => c.ok).length}/${report.checks.length} browser feature checks passed` });
      fs.writeFileSync(mergeInto, JSON.stringify(doc, null, 1));
    } catch (e) { console.error('merge failed: ' + e.message); }
  }
  reap(); process.exit(code);
}
process.on('uncaughtException', (e) => { if (gaveUp) return; console.error('FAIL uncaught in phase "' + phase + '":', e && e.message); failed++; finish(1); });
setTimeout(() => { gaveUp = true; console.error(`FAIL watchdog: stuck in phase "${phase}"`); failed++; finish(3); }, BUDGET_MS);

const launch = { headless: true, timeout: 30000, args: ['--no-sandbox', '--disable-dev-shm-usage', '--zx-marker=' + MARKER] };
if (process.env.CHROME_PATH) launch.executablePath = process.env.CHROME_PATH;
else if (process.env.ZX_BROWSER_CHANNEL) launch.channel = process.env.ZX_BROWSER_CHANNEL; // the Chrome already installed on the machine, no download
browser = await chromium.launch(launch);
const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 } });
const page = await ctx.newPage();
page.setDefaultTimeout(8000);
const errors = [];
page.on('pageerror', (e) => errors.push(e.message));

// a project with files, so the "forgotten" card has something to read
const proj = path.join(home, 'projects', 'demo');
fs.mkdirSync(proj, { recursive: true });
fs.writeFileSync(path.join(proj, 'main.py'), 'import os\nk = os.getenv("X")\n# TODO later\n');

const jsonBody = (o) => ({ status: 200, contentType: 'application/json', body: JSON.stringify(o) });
const posted = {};
await page.route('**/api/quick-ask', (r) => { posted.quick = r.request().postData(); r.fulfill(jsonBody({ answer: 'رد تجريبي من الاختبار' })); });
await page.route('**/api/chat/send', (r) => { posted.send = r.request().postData(); r.fulfill(jsonBody({ ok: true, reply: 'تمام', model: 'm', hints: [{ kind: 'forgot', text: 'انت قلت «الفاتورة» والرد ما رجعش ليها.', trace: 'كلامك: هبعتلك الفاتورة' }, { kind: 'swap', text: 'ممكن نبدل axios بـfetch: fetch موجود في المتصفح وفي Node', trace: 'package.json' }] })); });
await page.route('**/api/chat/edit', (r) => { posted.edit = r.request().postData(); r.fulfill(jsonBody({ ok: true, resend: 'سؤال مع توضيح' })); });
let history = [{ who: 'user', text: 'اعمللي صفحة دخول' }, { who: 'company', text: 'تمام، ده الرد الأول راجع https://example.com/live وكمان https://example.com/dead' }];
await page.route('**/api/chat/history*', (r) => r.fulfill(jsonBody(history)));
let ledger = null;
await page.route('**/api/ledger*', (r) => ledger ? r.fulfill(jsonBody(ledger)) : r.continue());
await page.route('**/api/sources/check', (r) => r.fulfill(jsonBody({ ok: true, sources: [
  { url: 'https://example.com/live', status: 200, ok: true, title: 'مثال شغال' },
  { url: 'https://example.com/dead', status: 404, ok: false, error: 'الصفحة ردت 404' },
] })));
await page.route('**/api/d/lan', (r) => r.fulfill(jsonBody({ ok: true, urls: ['http://192.168.1.50:8787'], loopback_only: false, status: 'ok' })));
await page.route('**/api/context/meter', (r) => r.fulfill(jsonBody({ meter: { tokens: 42, percent: 2, level: 'ok' } })));
await page.route('**/api/usage/history*', (r) => r.fulfill(jsonBody({ days: [{ date: '2026-12-03', requests: 5, failures: 1, avg_ms: 120, providers: { groq: 3, google: 2 } }, { date: '2026-12-04', requests: 9, failures: 0, avg_ms: 90, providers: { groq: 9 } }] })));
await page.addInitScript(() => {
  window.__spoken = [];
  try { window.speechSynthesis.speak = (u) => { window.__spoken.push(u.text); }; window.speechSynthesis.cancel = () => {}; } catch (e) {}
});

const ready = () => page.waitForFunction(() => typeof go === 'function' && document.getElementById('nav') && document.getElementById('nav').children.length > 3 && typeof S !== 'undefined').then(() => page.waitForLoadState('networkidle', { timeout: 10000 }).catch(() => {}));
const goto_ = async (k) => { await page.evaluate((k) => go(k), k); await page.waitForTimeout(500); };
// waitCfg: انتظر الشرط نفسه في حالة السيرفر بدل نوم ثابت. الفحص لازم يقيس القدرة،
// مش سرعة الرانر: الرانر البطيء مش عيب في البرنامج.
async function waitCfg(page, url, pred, timeout = 8000) {
  const end = Date.now() + timeout;
  let last = null;
  while (Date.now() < end) {
    last = await page.evaluate((u) => fetch(u).then((r) => r.json()), url);
    if (pred(last)) return last;
    await page.waitForTimeout(100);
  }
  return last;
}

phase = 'load'; await page.goto(base, { waitUntil: 'domcontentloaded' });
await ready();
const txt = (sel) => page.locator(sel).first().innerText();

try {
  phase = 'A56 error explain'; await goto_('err');
  await page.fill('#eex', 'panic: runtime error: index out of range [3] with length 3\n\ngoroutine 1 [running]:\nmain.main()\n\t/app/main.go:12 +0x1d');
  await page.click('button:has-text("اشرحهولي")');
  await page.waitForFunction(() => { const o = document.getElementById('eexout'); return o && o.innerText.length > 20 && !o.innerText.includes('بحلل'); });
  const t = await txt('#eexout');
  check('F-A56-error-explain-card', /index out of range|main\.go|panic/i.test(t) || t.length > 30, 'card text: ' + t.slice(0, 120).replace(/\s+/g, ' '));

  phase = 'A96 QR'; await goto_('set');
  await page.waitForFunction(() => document.querySelector('#lanqr svg'));
  const rects = await page.evaluate(() => { const p = document.querySelector('#lanqr svg path'); return p ? (p.getAttribute('d').match(/M/g) || []).length : 0; });
  const sz = await page.locator('#lanqr svg').first().boundingBox();
  check('F-A96-qr-draws', rects > 100 && sz && sz.width > 100, `dark modules=${rects} size=${sz && Math.round(sz.width)}x${sz && Math.round(sz.height)}; the QR is not scanned here, only drawn`);
  await page.locator('#lanqr').screenshot({ path: path.join(out, 'qr.png') });
  const qrText = await txt('#lanqr');
  check('F-A96b-qr-covers-chat-and-status', qrText.includes('/chat') && qrText.includes('/#dash'), 'the QR card offers both the chat page and the status page: ' + qrText.replace(/\s+/g, ' ').slice(0, 120));

  phase = 'A102 simple mode'; await goto_('set');
  await page.waitForFunction(() => document.getElementById('simplem') && document.getElementById('simplem').innerText.includes('مقفول'));
  await page.click('#simplem button');
  await page.waitForFunction(() => document.getElementById('simplem').innerText.includes('شغّال'));
  const on = await page.evaluate(() => fetch('/api/simple-mode').then((r) => r.json()));
  check('F-A102-simple-mode-toggle', on.on === true, 'after the click the backend says on=' + on.on);
  await page.reload({ waitUntil: 'domcontentloaded' }); await ready(); await goto_('set');
  await page.waitForFunction(() => document.getElementById('simplem') && document.getElementById('simplem').innerText.includes('شغّال'));
  check('F-A102-simple-mode-persists', true, 'still on after a page reload');
  await page.click('#simplem button'); await page.waitForFunction(() => document.getElementById('simplem').innerText.includes('مقفول'));

  phase = 'A105 idle'; await goto_('set');
  await page.waitForSelector('#idle_on');
  const before = await page.isChecked('#idle_on');
  await page.check('#idle_on'); await page.fill('#idle_pr', 'demo');
  await page.click('button:has-text("احفظ")'.replace('احفظ', 'احفظ') + ':near(#idle_bud)').catch(async () => { await page.locator('#idlem button', { hasText: 'احفظ' }).first().click(); });
  const cfg = await waitCfg(page, '/api/idle/config', (c) => !!(c && c.config && c.config.enabled === true && (c.config.projects || []).includes('demo')));
  check('F-A105-idle-card-saves', before === false && cfg.config && cfg.config.enabled === true && (cfg.config.projects || []).includes('demo'), `default off=${before === false}; saved enabled=${cfg.config && cfg.config.enabled} projects=${cfg.config && cfg.config.projects}; no idle batch was proposed (that spends a request)`);
  await page.uncheck('#idle_on'); await page.locator('#idlem button', { hasText: 'احفظ' }).first().click(); await page.waitForTimeout(500);

  phase = 'A99 ratings'; await goto_('dash');
  await page.waitForSelector('#ratem button');
  page.once('dialog', (d) => d.accept('تمام'));
  await page.locator('#ratem button').nth(3).click();
  await page.waitForFunction(() => /تقييم/.test(document.getElementById('ratem').innerText) && /4/.test(document.getElementById('ratem').innerText));
  const rs = await page.evaluate(() => fetch('/api/ratings').then((r) => r.json()));
  check('F-A99-rating-click-saves', rs.summary && rs.summary.count >= 1, 'summary=' + JSON.stringify(rs.summary));

  phase = 'A103 quick ask'; await goto_('dash');
  await page.keyboard.press('Control+j');
  await page.waitForSelector('#qaq');
  await page.fill('#qaq', 'ايه الفرق بين TCP و UDP؟'); await page.press('#qaq', 'Enter');
  await page.waitForFunction(() => document.getElementById('qar').innerText.includes('رد تجريبي'));
  check('F-A103-ctrl-j-box', /TCP/.test(posted.quick || ''), 'Ctrl+J opened the box, Enter posted the question, the (test) answer showed');
  await page.press('#qaq', 'Escape');
  check('F-A103-escape-closes', !(await page.locator('#qa').isVisible()), 'Escape closes the box');

  phase = '131 plan percentage';
  await page.evaluate(() => fetch('/api/projects/create', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ Name: 'pctdemo' }) }));
  await goto_('plan');
  await page.waitForFunction(() => { const e = document.getElementById('planpct'); return e && e.textContent.trim().length > 0; }, { timeout: 15000 });
  const pctText = await txt('#planpct');
  check('F-131-plan-percentage-line', /%/.test(pctText) || /مفيش نسبة إنجاز/.test(pctText), 'the plan page states the real completion: ' + pctText.replace(/\s+/g, ' ').slice(0, 120));

  phase = '47 source check button';
  await goto_('chat');
  await page.waitForSelector('button:has-text("المصادر")', { timeout: 15000 });
  await page.locator('button:has-text("المصادر")').last().click();
  await page.waitForSelector('#srcchk1', { timeout: 15000 });
  const srcText = await txt('#srcchk1');
  check('F-47-source-check-shows-live-and-dead', /✅/.test(srcText) && /❌/.test(srcText) && /404/.test(srcText) && /مش إن الكلام/.test(srcText),
    'the box under the answer shows each link as live or dead with the real status: ' + srcText.replace(/\s+/g, ' ').slice(0, 160));

  phase = '235 self review and 11 suggestions are visible and never applied alone';
  await page.goto(base + '?r=235#gates'); await page.waitForTimeout(1200);
  await page.waitForFunction(() => /مابيعدلش حاجة لوحده/.test(document.body.textContent), { timeout: 15000 });
  await page.evaluate(() => srRun());
  await page.waitForFunction(() => { const e = document.getElementById('srl'); return e && e.textContent.trim().length > 0; }, { timeout: 30000 });
  const srText = await txt('#srl') + ' ' + await txt('#srm');
  const srApi = await page.evaluate(() => fetch('/api/selfreview').then((r) => r.json()));
  check('F-235-selfreview-card', !/object Object/.test(srText) && (srApi.proposals !== undefined) && (/هيتحسن/.test(srText) || /مفيش مقترحات|مصدر البرنامج مش موجود/.test(srText)),
    `self review card: ${srText.replace(/\s+/g, ' ').slice(0, 150)}`);
  const accBefore = await page.evaluate(() => fetch('/api/status').then((r) => r.json()).then((j) => (j.accounts || []).length));
  await page.goto(base + '?r=11#prov'); await page.waitForTimeout(1500);
  await page.waitForFunction(() => { const e = document.getElementById('sugl'); return e && e.textContent.trim() && !/بتحمّل/.test(e.textContent); }, { timeout: 15000 });
  const sugText = await txt('#sugl');
  const sugApi = await page.evaluate(() => fetch('/api/suggest').then((r) => r.json()));
  const accAfter = await page.evaluate(() => fetch('/api/status').then((r) => r.json()).then((j) => (j.accounts || []).length));
  check('F-11-suggestions-card', (sugApi.items || []).length >= 3 && accBefore === accAfter && !/object Object/.test(sugText) && /مش بتتضاف/.test(await txt('#sug')),
    `suggestions card lists ${(sugApi.items || []).length} items and added none (accounts ${accBefore} -> ${accAfter})`);

  phase = '218 rafeeq log and marketing scope';
  await page.evaluate(() => fetch('/api/owner/register', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ Username: 'mo', Password: 'Zaynox-test-2026' }) }).then((r) => r.json()).catch(() => ({})));
  await page.goto(base + '?r=218#friends'); await page.waitForTimeout(1200);
  await page.waitForFunction(() => { const e = document.getElementById('rq_log'); return e && e.textContent.trim() && !/بتحمّل/.test(e.textContent); }, { timeout: 15000 });
  const logText = await txt('#rq_log');
  const logApi = await page.evaluate(() => fetch('/api/d/rafeeq-log?limit=5').then((r) => r.json()));
  check('F-218-rafeeq-log-card', logText.length > 5 && (logApi.events !== undefined) && !/sk-[A-Za-z0-9]{8}/.test(logText) && !/object Object/.test(logText),
    `friends page log card: ${logText.replace(/\s+/g, ' ').slice(0, 140)}`);
  await page.goto(base + '?r=218b#mkt'); await page.waitForTimeout(1500);
  await page.waitForFunction(() => { const e = document.getElementById('mkscope'); return e && e.textContent.trim() && !/بتحمّل/.test(e.textContent); }, { timeout: 15000 });
  const scopeText = await txt('#mkscope');
  const scopeApi = await page.evaluate(() => fetch('/api/mkt/scope').then((r) => r.json()));
  check('F-218-marketing-scope', /داخل النطاق/.test(scopeText) && /محتاج حسابك/.test(scopeText) && /خارج النطاق/.test(scopeText) && /Google/.test(scopeText) && (scopeApi.in || []).length >= 4,
    `marketing scope card: ${scopeText.replace(/\s+/g, ' ').slice(0, 160)}`);

  phase = '215 youtube video package from a script';
  await page.goto(base + '?r=215#mkt'); await page.waitForTimeout(1500);
  await page.waitForFunction(() => document.getElementById('yts') !== null, { timeout: 15000 });
  await page.fill('#ytt', 'شرح زينوكس في دقيقة');
  await page.fill('#yts', 'زينوكس بيجمع كل حساباتك في مكان واحد.\nلما حساب يخلص بيحول لواحد تاني من غير ما تقطع.\nوفيه فحص للمشروع بيقولك إيه الناقص قبل التسليم.\nكل حاجة بتشتغل على جهازك.');
  await page.evaluate(() => ytMake());
  await page.waitForFunction(() => { const o = document.getElementById('ytout'); return o && o.textContent.trim() && o.textContent.trim() !== 'بيجهّز...'; }, { timeout: 60000 });
  const ytText = await txt('#ytout');
  check('F-215-youtube-video-package', /مشهد|ثانية|ffmpeg/.test(ytText) && !/object Object|undefined/.test(ytText) && /\d+s → \d+s/.test(ytText),
    `the marketing page built a youtube package: ${ytText.replace(/\s+/g, ' ').slice(0, 180)}`);

  phase = '202 the twelve engineering tools on the kit page';
  await page.goto(base + '?r=202#kit'); await page.waitForTimeout(1500);
  await page.waitForFunction(() => { const t = document.getElementById('tk'); return t && t.querySelectorAll('tr').length >= 12; }, { timeout: 15000 });
  const kitText = await txt('#tk');
  const kitApi = await page.evaluate(() => fetch('/api/d/eng-tools').then((r) => r.json()));
  const names = ['semgrep', 'gitleaks', 'ast-grep', 'osv-scanner', 'golangci-lint', 'keploy', 'CrewAI', 'promptfoo', 'LightRAG', 'Context7', 'LLMLingua', 'Langfuse'];
  const missing = names.filter((n) => !kitText.includes(n));
  check('F-202-eng-tools-list', (kitApi.tools || []).length === 12 && missing.length === 0 && /جاهزة|مقفولة/.test(kitText) && !/sk-[A-Za-z0-9]{8}/.test(kitText),
    `kit page lists ${(kitApi.tools || []).length} tools, missing from the page: ${missing.join(',') || 'none'}`);
  await page.evaluate(() => tkRun(11));
  await page.waitForFunction(() => { const o = document.getElementById('tkout'); return o && o.textContent.trim() && o.textContent.trim() !== 'بيشتغل...'; }, { timeout: 20000 });
  const traceOut = await txt('#tkout');
  check('F-202-eng-tools-run-trace', traceOut.length > 3 && !/مش عارف/.test(traceOut) && !/object Object/.test(traceOut),
    `running the trace tool on the page returned: ${traceOut.replace(/\s+/g, ' ').slice(0, 120)}`);

  phase = '220 rafeeq catalog on the friends page';
  await page.evaluate(() => fetch('/api/owner/register', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ Username: 'mo', Password: 'Zaynox-test-2026' }) }).then((r) => r.json()).catch(() => ({})));
  await page.goto(base + '?r=220#friends'); await page.waitForTimeout(1200);
  await page.waitForFunction(() => { const e = document.getElementById('rq_cat'); return e && e.textContent.trim().length > 0 && !/بتحمّل/.test(e.textContent); }, { timeout: 15000 });
  const catText = await txt('#rq_cat');
  const catApi = await page.evaluate(() => fetch('/api/d/rafeeq-catalog').then((r) => r.json()));
  check('F-220-rafeeq-catalog-sections', /المزودين/.test(catText) && /الإضافات والأدوات/.test(catText) && (catApi.sections || []).length === 2 && /مش بتظهر هنا|من غير أي مفتاح/.test(await txt('#v')),
    `friends page lists what a friend sees: ${catText.replace(/\s+/g, ' ').slice(0, 160)}`);

  phase = '216 marketing visits and stop point';
  await page.evaluate(() => fetch('/api/projects/create', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ Name: 'mktdemo' }) }));
  await page.evaluate(() => fetch('/api/mkt/beacon', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ project: 'mktdemo', path: '/preview/mktdemo/', pct: 100, visitor: 'browser-visitor-1' }) }).then((r) => r.json()));
  await page.evaluate(() => localStorage.setItem('prj', 'mktdemo'));
  await page.goto(base + '?r=216#mkt'); await page.waitForTimeout(1200);
  await page.waitForFunction(() => { const b = document.getElementById('mktBody'); return b && /زائر مختلف/.test(b.textContent); }, { timeout: 15000 });
  const mktText = await txt('#mktBody');
  const mktStats = await page.evaluate(() => fetch('/api/marketing/stats?project=mktdemo').then((r) => r.json()));
  check('F-216-marketing-visits-and-stop-point', /زائر مختلف/.test(mktText) && /أبعد نقطة/.test(mktText) && mktStats.visits >= 1 && (mktStats.scroll || []).some((x) => x.max_pct === 100),
    `marketing card shows visits=${mktStats.visits} and stop point=${JSON.stringify((mktStats.scroll || [])[0] || {})}`);

  phase = '100 auto build panel';
  await page.goto(base + '?r=100#run'); await page.waitForTimeout(900);
  await page.waitForFunction(() => { const e = document.getElementById('ab'); return e && e.textContent.trim().length > 0; }, { timeout: 15000 });
  const abText = await txt('#ab');
  const abApi = await page.evaluate(() => fetch('/api/project/autobuild?project=').then((r) => r.json()));
  const abOff = await page.evaluate(() => fetch('/api/project/autobuild', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ enabled: false }) }).then((r) => r.json()));
  const abBack = await page.evaluate(() => fetch('/api/project/autobuild', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ enabled: true }) }).then((r) => r.json()));
  check('F-100-auto-build-panel', /البناء التلقائي/.test(abText) && /ابنِ دلوقتي/.test(abText) && abApi.enabled === true && abOff.enabled === false && abBack.enabled === true,
    `run page shows "${abText.replace(/\s+/g, ' ').slice(0, 120)}", toggle off=${abOff.enabled}, back on=${abBack.enabled}`);

  phase = '57 preview device frames + live refresh';
  await page.goto(base + '?r=57#run'); await page.waitForTimeout(900);
  await page.waitForSelector('#pf', { timeout: 15000 });
  await page.click('#pv-phone'); await page.waitForTimeout(150);
  const wPhone = await page.evaluate(() => document.getElementById('pf').style.width);
  await page.click('#pv-desk'); await page.waitForTimeout(150);
  const wDesk = await page.evaluate(() => document.getElementById('pf').style.width);
  await page.click('#pv-live');
  await page.waitForTimeout(3600);
  const live = await page.evaluate(() => ({ ticks: window._pvTicks || 0, src: document.getElementById('pf').getAttribute('src') || '', label: document.getElementById('pv-live').textContent }));
  await page.click('#pv-live'); await page.waitForTimeout(200);
  check('F-57-preview-device-frames-and-live-refresh', wPhone === '390px' && wDesk === '100%' && live.ticks >= 1 && /_pv=/.test(live.src) && /وقف/.test(live.label),
    `phone frame=${wPhone}, desktop=${wDesk}, live refresh ticks=${live.ticks} src has cache-buster=${/_pv=/.test(live.src)}, button says "${live.label}"`);

  phase = '167 productivity panel';
  await page.goto(base + '?r=167#dash'); await page.waitForTimeout(900);
  await page.waitForFunction(() => { const e = document.getElementById('d_prod'); return e && e.textContent.trim().length > 0; }, { timeout: 15000 });
  const prodText = await txt('#d_prod');
  const prodApi = await page.evaluate(() => fetch('/api/d/productivity?days=14').then((r) => r.json()));
  check('F-167-productivity-panel', Array.isArray(prodApi.days) && prodApi.days.length === 14 && /(مفيش نشاط في الفترة دي|طلب)/.test(prodText) && /لوجات/.test(prodText),
    'the dashboard panel draws one row per day from the real request logs (14 days): ' + prodText.replace(/\s+/g, ' ').slice(0, 160));

  phase = '122 hallucination check button';
  await page.goto(base + '?r=122#chat'); await page.waitForTimeout(900);
  await page.waitForSelector('button:has-text("كشف الهلوسة")', { timeout: 15000 });
  await page.locator('button:has-text("كشف الهلوسة")').last().click();
  await page.waitForSelector('[id^=hallchk]', { timeout: 15000 });
  const hallText = await txt('[id^=hallchk]');
  check('F-122-hallucination-check-button', /(الفحص:|مفيش ادعاءات)/.test(hallText) && /مش بيحكم/.test(hallText),
    'the box under the answer lists what the answer claims and whether the project has it: ' + hallText.replace(/\s+/g, ' ').slice(0, 200));

  phase = '173 quick ask key follows the shortcut map';
  await page.evaluate(() => fetch('/api/d/shortcuts/set', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: 'quickask', keys: 'Ctrl+Shift+J' }) }));
  await page.reload(); await page.waitForTimeout(900);
  await page.keyboard.press('Control+Shift+j'); await page.waitForTimeout(250);
  const openedNew = await page.locator('#qa').isVisible().catch(() => false);
  if (openedNew) await page.keyboard.press('Escape');
  await page.keyboard.press('Control+j'); await page.waitForTimeout(250);
  const openedOld = await page.locator('#qa').isVisible().catch(() => false);
  if (openedOld) await page.keyboard.press('Escape');
  check('F-173-quick-ask-key-follows-the-map', openedNew && !openedOld, `key changed to Ctrl+Shift+J: new key opened=${openedNew}, old key opened=${openedOld}`);
  await page.evaluate(() => fetch('/api/d/shortcuts/set', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: 'quickask', keys: '' }) }));

  phase = '27 token cap in settings';
  await page.goto(base + '?r=27#set'); await page.waitForTimeout(800);
  await page.waitForFunction(() => { const e = document.getElementById('mtok'); return e && e.value; }, { timeout: 15000 });
  const cap0 = await page.inputValue('#mtok');
  await page.fill('#mtok', '512');
  await page.locator('#mtok').locator('xpath=following-sibling::button[1]').click();
  await page.waitForTimeout(500);
  const capSaved = await page.evaluate(() => fetch('/api/engine/maxtokens').then((r) => r.json()));
  await page.goto(base + '?r=27b#set'); await page.waitForTimeout(900);
  await page.waitForFunction(() => { const e = document.getElementById('mtok'); return e && e.value; }, { timeout: 15000 });
  const capAfterReload = await page.inputValue('#mtok');
  const capNote = await txt('#mtokm');
  check('F-27-token-cap-card', cap0 === '4096' && capSaved.max_tokens === 512 && capAfterReload === '512' && /4096/.test(capNote),
    `default shown=${cap0}, saved=${capSaved.max_tokens}, after reload=${capAfterReload}, note="${capNote}"`);
  await page.evaluate(() => fetch('/api/engine/maxtokens', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ max_tokens: 0 }) }));

  phase = 'A107 key guess + A111 cap + A185 filter'; await goto_('prov');
  await page.waitForSelector('#key');
  await page.fill('#key', 'gsk_abcdefghijklmnop1234');
  await page.waitForFunction(() => { const e = document.getElementById('keyguess'); return e && e.innerText.includes('Groq'); });
  check('F-A107-key-guess', true, 'typing a gsk_ key shows a Groq guess; the key was not submitted');
  await page.fill('#key', '');
  await page.waitForSelector('#cap_groq');
  await page.fill('#cap_groq', '2');
  await page.locator('#cap_groq').locator('xpath=following-sibling::button').click();
  await page.waitForFunction(() => document.getElementById('msg') && document.getElementById('msg').innerText.includes('اتسجل'));
  await page.reload({ waitUntil: 'domcontentloaded' }); await ready(); await goto_('prov');
  await page.waitForSelector('#cap_groq');
  check('F-A111-cap-field', (await page.inputValue('#cap_groq')) === '2', 'cap saved from the provider table and shown again after reload');
  await page.fill('#cap_groq', '0'); await page.locator('#cap_groq').locator('xpath=following-sibling::button').click(); await page.waitForTimeout(500);
  await page.fill('#provq', 'Groq');
  await page.waitForTimeout(300);
  const vis = await page.evaluate(() => [...document.querySelectorAll('#provs tr')].slice(1).filter((tr) => tr.style.display !== 'none').map((tr) => tr.textContent.slice(0, 20)));
  const all = await page.evaluate(() => document.querySelectorAll('#provs tr').length - 1);
  check('F-A185-provider-filter', vis.length >= 1 && vis.length < all && vis.every((v) => /Groq/i.test(v)), `visible ${vis.length} of ${all} rows for "Groq"`);
  await page.screenshot({ path: path.join(out, 'prov.png') });

  phase = 'A112 forgotten'; await page.evaluate(() => { PRJ = 'demo'; }); await goto_('plan');
  await page.waitForSelector('#phl'); await page.evaluate(() => phlShow());
  // الكارت بيتحسب من السيرفر: نستنى النص نفسه بدل نوم ثابت
  await page.waitForFunction(() => { const el = document.getElementById('phl'); return el && /README|TODO|نسيته/.test(el.innerText); }, { timeout: 8000 }).catch(() => {});
  const ph = await txt('#phl');
  check('F-A112-forgotten-card', ph.includes('ممكن تكون نسيته') && /README/.test(ph) && /TODO/.test(ph), 'health card lists: ' + ph.replace(/\s+/g, ' ').slice(0, 160));

  phase = 'A159 kanban'; 
  ledger = [{ num: 1, phase: 'م1', step: 'أ', status: 'pending', text: 'خطوة أولى', gates_passed: '' }, { num: 2, phase: 'م1', step: 'ب', status: 'running', text: 'خطوة تانية', gates_passed: '' }, { num: 3, phase: 'م1', step: 'ج', status: 'accepted', text: 'خطوة تالتة', gates_passed: 'build' }];
  await goto_('plan'); await page.waitForSelector('#lr button:has-text("كانبان")');
  await page.click('#lr button:has-text("كانبان")'); await page.waitForTimeout(400);
  const kb = await txt('#lr');
  check('F-A159-kanban', /مستنية/.test(kb) && /اتقبلت/.test(kb) && /خطوة أولى/.test(kb) && /خطوة تالتة/.test(kb) && !/undefined/.test(kb), 'kanban columns and cards render (plan rows were supplied by the test, not generated)');
  await page.locator('#lr').screenshot({ path: path.join(out, 'kanban.png') });
  await page.evaluate(() => planViewSet('table')); ledger = null;

  phase = 'chat: A144 read aloud + A109 retry'; await page.evaluate(() => { PRJ = 'demo'; }); await goto_('chat');
  await page.waitForSelector('#cm .cmsg'); await page.waitForTimeout(300);
  await page.locator('#cm .cmsg').nth(1).locator('button[title="اقراها بصوت"]').click();
  // the button now asks the machine voice first and falls back to the browser's, so the
  // stub is reached a moment later than the click
  await page.waitForFunction(() => (window.__spoken || []).length > 0, null, { timeout: 5000 }).catch(() => {});
  const sp = await page.evaluate(() => window.__spoken);
  check('F-A144-read-aloud-calls-speech', sp.length === 1 && sp[0].includes('الرد الأول'), 'the button hands the message text to speechSynthesis (stubbed). NOT verified: that any sound is heard');
  // 144, the other direction: he talks and the program writes what it heard into the box.
  // The recognizer is stubbed (a headless browser has no microphone), so this proves the
  // wiring: the right language, the transcript in the composer, and the button saying it
  // is listening. NOT verified: that a real microphone is heard.
  await page.evaluate(() => {
    window.__heard = [];
    class FakeSR {
      constructor() { window.__heard.push('new'); }
      start() { window.__heard.push('start:' + this.lang); setTimeout(() => { if (this.onresult) this.onresult({ resultIndex: 0, results: [[{ transcript: 'اعمل لي خطة للمشروع' }]] }); }, 60); }
      stop() { window.__heard.push('stop'); }
    }
    window.SpeechRecognition = FakeSR;
    window.webkitSpeechRecognition = FakeSR;
  });
  // nothing may sit over the button: the quick-ask box is an overlay and a click that lands
  // on it would prove nothing about the mic
  await page.evaluate(() => { if (typeof qaClose === 'function') qaClose(); });
  await page.click('#mic');
  await page.waitForTimeout(400);
  const heard = await page.evaluate(() => window.__heard);
  const said = await page.evaluate(() => (document.getElementById('ct') ? document.getElementById('ct').value : ''));
  check('F-A144-mic-writes-what-it-heard', heard.includes('start:ar-EG') && said.includes('خطة'), `the mic button listens in Arabic and puts the transcript in the composer (heard: ${heard.join(',')} · composer: ${said.slice(0, 60)})`);
  page.once('dialog', (d) => d.accept('اقصر من كده'));
  await page.locator('#cm .cmsg').nth(1).locator('button[title="حاول تاني بتوضيح"]').click();
  await page.waitForFunction(() => true); await page.waitForTimeout(800);
  check('F-A109-retry-with-clarification', /توضيح: اقصر من كده/.test(posted.edit || '') && /سؤال مع توضيح/.test(posted.send || ''), 'edit body carried the clarification, then the resend went to /api/chat/send (both answered by the test)');

  // 46: the company speaks up inside the chat itself, and every line it says shows where it
  // came from. The reply is answered by the test; the hints are the ones the endpoint sends.
  phase = 'chat hints';
  await goto_('chat');
  await page.waitForSelector('#ct');
  await page.fill('#ct', 'هبعتلك الفاتورة');
  await page.evaluate(() => { window.__errs = []; window.addEventListener('error', (e) => window.__errs.push(String(e.message))); });
  await page.click('#cs');
  await page.waitForTimeout(2500);
  const hintsText = await page.evaluate(() => { const e = document.getElementById('chh'); return e ? e.innerText : ''; });
  const diag = await page.evaluate(() => ({ cst: (document.getElementById('cst') || {}).textContent || '', errs: window.__errs || [], hasHintShow: typeof hintShow === 'function', cm: (document.getElementById('cm') || {}).children ? document.getElementById('cm').children.length : -1 }));
  check('F-A46-chat-hints-under-the-reply', hintsText.includes('فاتك') && hintsText.includes('الفاتورة') && hintsText.includes('ممكن نبدل') && hintsText.includes('package.json'), `the chat shows what he missed and what could be swapped, each with its trace: ${hintsText.replace(/\n/g, ' · ').slice(0, 160)} [diag ${JSON.stringify(diag)}]`);

  // 5: the protocol calibration runs inside the program with the stored key. This machine has
  // no account, so the honest answer is "no key stored", not a silent failure and not a fake run.
  phase = 'calibration without a key';
  await goto_('set');
  await page.waitForSelector('#pcalc button');
  await page.click('#pcalc button');
  await page.waitForFunction(() => { const e = document.getElementById('pcal'); return e && /مفيش مفتاح مخزّن/.test(e.innerText); }, null, { timeout: 8000 });
  const calibNoKey = await page.evaluate(() => document.getElementById('pcal').innerText);
  check('F-A5-calibration-says-when-there-is-no-stored-key', /مفيش مفتاح مخزّن/.test(calibNoKey) && /0 طلب/.test(calibNoKey), `the calibration says plainly that no key is stored and makes no call: ${calibNoKey.replace(/\n/g, ' · ').slice(0, 140)}`);
  const calibRows = await page.evaluate(() => {
    calibRender({ calls: 2, saved: '/tmp/x.json', note: 'n', rows: [
      { protocol: 'OpenAI-compatible', provider: 'p', model: 'm-small', ok: true, ms: 412, reply: 'OK' },
      { protocol: 'Anthropic', provider: 'a', model: 'haiku-x', ok: false, ms: 88, error_kind: 'المفتاح مرفوض' },
    ] });
    return document.getElementById('pcal').innerText;
  });
  check('F-A5-calibration-table-shows-model-time-and-error', /m-small/.test(calibRows) && /412ms/.test(calibRows) && /المفتاح مرفوض/.test(calibRows) && /رد/.test(calibRows) && /فشل/.test(calibRows), `the calibration table shows the model, the time and the error kind: ${calibRows.replace(/\n/g, ' · ').slice(0, 150)}`);

  // 75: the portable bundle is made from the real data and the card reports real numbers.
  phase = 'portable bundle';
  await goto_('set');
  await page.waitForSelector('#portc button');
  await page.click('#portc button');
  await page.waitForFunction(() => { const e = document.getElementById('portm'); return e && /sha256/.test(e.innerText); }, null, { timeout: 8000 });
  const portText = await page.evaluate(() => document.getElementById('portm').innerText);
  check('F-A75-portable-bundle-reports-real-numbers', /تم: \d+ ملف/.test(portText) && /sha256/.test(portText) && /\d+ مشروع/.test(portText), `the portable card reports the real bundle: ${portText.replace(/\n/g, ' · ').slice(0, 150)}`);

  phase = 'privacy card'; await goto_('set');
  await page.waitForFunction(() => { const e = document.getElementById('privc'); return e && e.innerText.includes('Node.js') && e.innerText.includes('GitHub') && e.innerText.includes('Pollinations'); });
  check('F-privacy-card-shows-languages-and-outbound', true, 'settings card lists Go/Python/Node.js, GitHub, providers, Pollinations');

  phase = 'token counter'; await page.evaluate(() => { PRJ = 'demo'; }); await goto_('chat');
  await page.locator('#ct').fill('رسالة تجريبية لعدّاد التوكن');
  await page.waitForFunction(() => document.getElementById('ctok') && document.getElementById('ctok').innerText.includes('توكن'), null, { timeout: 4000 });
  const tokBox = await page.evaluate(() => { const c = document.getElementById('ct').getBoundingClientRect(); const t = document.getElementById('ctok').getBoundingClientRect(); return { under: t.top >= c.bottom - 2, text: document.getElementById('ctok').innerText }; });
  check('F-token-counter-under-input', tokBox.under && /42/.test(tokBox.text), `typing shows the token count under the input box: "${tokBox.text.trim()}"`);

  phase = 'usage chart'; await goto_('dash');
  await page.waitForFunction(() => { const e = document.getElementById('d_usage'); return e && e.innerText.includes('طلب'); }, null, { timeout: 5000 });
  const chart = await page.evaluate(() => { const e = document.getElementById('d_usage'); return { bars: e.querySelectorAll('div[title]').length, legend: e.innerText.includes('groq') && e.innerText.includes('google') }; });
  check('F-usage-chart-draws-bars', chart.bars >= 2 && chart.legend, `usage card draws per-day stacked bars with a provider legend (stubbed history): ${chart.bars} bar segments`);

  phase = 'Ctrl+K palette'; await goto_('dash');
  await page.keyboard.press('Control+k');
  await page.waitForFunction(() => { const o = document.getElementById('pal'); return o && o.style.display !== 'none' && document.querySelectorAll('#pallist div').length > 3; }, null, { timeout: 4000 });
  await page.locator('#palq').fill('اعدادات'); // no hamza on purpose: the filter normalizes أ/إ/آ
  await page.waitForTimeout(200);
  const palFirst = await page.evaluate(() => { const d = document.querySelector('#pallist div'); return d ? d.innerText : ''; });
  await page.keyboard.press('Enter');
  await page.waitForFunction(() => document.querySelector('#v h2') && document.querySelector('#v h2').innerText.includes('الإعدادات'), null, { timeout: 5000 });
  const palClosed = await page.evaluate(() => { const o = document.getElementById('pal'); return !o || o.style.display === 'none'; });
  check('F-ctrlk-palette-filters-and-navigates', palFirst.includes('الإعدادات') && palClosed, `Ctrl+K opens the palette, "اعدادات" matched "${palFirst}", Enter opened the settings page and the palette closed`);

  phase = 'cross-project search'; await goto_('plan');
  await page.locator('#fsq').fill('تسجيل الدخول');
  await page.locator('button:has-text("ابحث")').first().click();
  await page.waitForFunction(() => { const e = document.getElementById('fsr'); return e && (e.innerText.includes('مفيش نتايج') || e.innerText.trim().length > 10); }, null, { timeout: 5000 });
  const fsr = await page.evaluate(() => document.getElementById('fsr').innerText);
  check('F-cross-project-file-search', fsr.length > 5 && !fsr.includes('بدور'), `the plan-page card searches every project's files and renders project/file/line hits (real endpoint): ${fsr.trim().slice(0, 60).replace(/\n/g, ' ')}`);

  phase = 'provider-degradation alert'; // 135: a degrading provider raises an explicit dismissible alert on the chat pages
  await page.route('**/api/insights', (r) => r.fulfill(jsonBody({ rule_proposals: [], models: [], requests: 9, days: 1, degradation: [{ provider: 'groq', recent_fail_rate: 0.8, before_fail_rate: 0.1, recent_requests: 9, note: 'مزود groq بيفشل كتير في آخر ٦ ساعات (80%) مقارنة بقبل كده (10%). غالباً مشكلة عندهم مش عندك.' }] })));
  await page.evaluate(() => { for (const k of Object.keys(localStorage)) if (k.startsWith('deg:')) localStorage.removeItem(k); });
  await goto_('chat');
  await page.waitForFunction(() => { const e = document.getElementById('deg'); return e && e.innerText.includes('groq'); }, null, { timeout: 5000 });
  const degShown = await page.evaluate(() => document.getElementById('deg').innerText.includes('بيفشل'));
  await page.locator('#deg button:has-text("فهمت")').click();
  await page.waitForTimeout(300);
  await goto_('dash'); await goto_('chat');
  await page.waitForTimeout(500);
  const degGone = await page.evaluate(() => { const e = document.getElementById('deg'); return !e || !e.innerText.includes('groq'); });
  check('F-provider-degradation-alert', degShown && degGone, `dashboard chat shows the degradation alert (${degShown}) and it stays dismissed after navigation (${degGone})`);
  await page.evaluate(() => { for (const k of Object.keys(localStorage)) if (k.startsWith('deg:')) localStorage.removeItem(k); });
  await page.goto(base + 'chat', { waitUntil: 'domcontentloaded' });
  await page.waitForFunction(() => { const e = document.getElementById('deg'); return e && e.innerText.includes('groq'); }, null, { timeout: 5000 });
  check('F-provider-degradation-alert-chat2', true, 'the /chat page shows the same alert');
  await page.unroute('**/api/insights');
  await page.evaluate(() => { for (const k of Object.keys(localStorage)) if (k.startsWith('deg:')) localStorage.removeItem(k); });
  await page.goto(base, { waitUntil: 'domcontentloaded' });
  await page.waitForFunction(() => typeof go === 'function', null, { timeout: 8000 }).catch(() => {});

  phase = 'toast'; await goto_('dash');
  await page.evaluate(() => toast('رسالة اختبار للتنبيه'));
  const tb = await page.locator('body > .card.toast').first().boundingBox();
  const under = await page.evaluate((b) => { const e = document.elementFromPoint(b.x + b.width / 2, b.y + b.height / 2); return !!(e && e.closest && e.closest('.toast') && !e.closest('.toastx')); }, tb);
  check('F-toast-does-not-cover-what-is-under-it', !under, 'a click on the toast body goes to the page under it (pointer-events none)');
  await page.locator('body > .card.toast .toastx').click();
  check('F-toast-closes-on-one-click', (await page.locator('body > .card.toast').count()) === 0, 'the x button removes it');
  await page.evaluate(() => toast('تاني'));
  await page.waitForTimeout(4600);
  check('F-toast-leaves-by-itself-in-4s', (await page.locator('body > .card.toast').count()) === 0, 'gone after about 4 seconds');

  // 45: open the home page first and confirm every control there shows its line, before the
  // 17-page sweep (the sweep measures the same thing on every page, including this one).
  phase = 'home explanations';
  await goto_('dash');
  await page.waitForTimeout(300);
  await page.waitForFunction(() => document.querySelectorAll('#v .ehint').length >= 5, null, { timeout: 5000 }).catch(() => {});
  const dashHints = await page.evaluate(() => Array.from(document.querySelectorAll('#v .ehint')).map((e) => e.textContent.trim()).filter(Boolean));
  check('F-A45-home-controls-each-show-their-line', dashHints.length >= 5 && dashHints.every((t) => t.includes('·')), `الرئيسية: ${dashHints.length} سطر شرح ظاهر، مثال: ${(dashHints[0] || '').slice(0, 80)}`);

  phase = 'sweep: every page';
  // Every page in the side menu must draw without an uncaught error, with and without a project.
  // A page that throws stops the gate (found: the chat page threw on an undeclared constant).
  const NAVKEYS = await page.evaluate(() => NAV.map((x) => x[0]));
  const bad = [];
  const missingHints = [];
  let hintCount = 0;
  for (const withProject of [false, true]) {
    await page.evaluate((w) => { PRJ = w ? 'demo' : ''; }, withProject);
    for (const k of NAVKEYS) {
      const before = errors.length;
      await page.evaluate((k) => go(k), k);
      await page.waitForTimeout(150);
      // 45: wait for the lines to be painted instead of assuming a fixed delay is enough on a
      // page that draws from several requests (the settings page does); the cap keeps a page
      // that genuinely never paints from hanging the suite.
      await page.waitForFunction(() => document.querySelectorAll('#v .ehint').length > 0 ||
        !document.querySelector('#v button, #v input, #v select, #v textarea, #v a[href], #v [onclick]'), null, { timeout: 4000 }).catch(() => {});
      // 45: every interactive control must have its own line right under it, painted from the catalog.
      const m = await page.evaluate(() => {
        const v = document.getElementById('v');
        const els = Array.from(document.querySelectorAll('#v button, #v input, #v select, #v textarea, #v a[href], #v [onclick]')).filter((el) => !el.closest('#rb'));
        const miss = [];
        els.forEach((el) => {
          const nxt = el.nextElementSibling;
          if (!(nxt && nxt.classList && nxt.classList.contains('ehint') && nxt.textContent.trim().length > 10)) miss.push((el.id || (el.innerText || el.placeholder || el.tagName)).trim().slice(0, 18));
        });
        return { len: v ? v.innerText.length : 0, miss, hints: document.querySelectorAll('#v .ehint').length };
      });
      const len = m.len;
      const fresh = errors.slice(before);
      if (fresh.length || len < 10) bad.push(`${k}${withProject ? '+project' : ''}: ${fresh.length ? fresh[0] : 'empty page'}`);
      if (!withProject) { hintCount += m.hints; if (m.miss.length) missingHints.push(`${k}: ${m.miss.length} بلا شرح (${m.miss.slice(0, 3).join(',')})`); }
    }
  }
  check('F-A45-every-control-has-its-line-on-every-page', missingHints.length === 0 && hintCount > 100, `سطور الشرح على 17 صفحة: ${hintCount} سطر` + (missingHints.length ? ' | ناقص: ' + missingHints.join(' | ') : ' · كل عنصر تفاعلي جنبه سطره'));
  check('F-sweep-all-pages-draw', bad.length === 0, `${NAVKEYS.length} pages x 2 (no project / with project): ` + (bad.length ? bad.join(' | ') : 'all drew with no uncaught error'));
  // 45: the execution catalog opens for the page you are on and shows numbered steps
  {
    const before = errors.length;
    await page.evaluate((k) => go(k), 'plan');
    await page.waitForTimeout(300);
    const info = await page.evaluate(async () => {
      await rbOpen();
      await new Promise((r) => setTimeout(r, 600));
      const b = document.getElementById('rbb');
      const t = b ? b.innerText : '';
      const title = document.getElementById('rbt') ? document.getElementById('rbt').textContent : '';
      if (typeof rbClose === 'function') rbClose();
      return { title, one: /^\s*1\./m.test(t), two: /^\s*2\./m.test(t), len: t.length };
    });
    const fresh = errors.slice(before);
    check('F-A45-runbook-shows-numbered-steps-for-the-page-you-are-on', !fresh.length && info.one && info.two && info.title.indexOf('الخطة') >= 0, fresh.length ? fresh[0] : `title "${info.title}", steps 1 and 2 ${info.one && info.two ? 'shown' : 'missing'}, ${info.len} chars`);
  }
  // 54 + 63: the calm theme colours every page, not only the one you switched it on
  {
    const before = errors.length;
    const seen = [];
    await page.evaluate(() => setTheme('calm'));
    for (const k of ['dash', 'chat', 'plan']) {
      await page.evaluate((x) => go(x), k);
      await page.waitForTimeout(250);
      seen.push(await page.evaluate(() => {
        const bg = getComputedStyle(document.body).backgroundColor;
        const card = document.querySelector('#v .card');
        const cbg = card ? getComputedStyle(card).backgroundColor : 'none';
        return { bg, cbg };
      }));
    }
    await page.evaluate(() => setTheme('dark'));
    const fresh = errors.slice(before);
    // the chat page draws its own message list, not #v .card, so a page without a card is
    // not a failure: what must hold is the page background everywhere and the card colour
    // wherever a card exists
    const cards = seen.filter((x) => x.cbg !== 'none');
    const calm = seen.every((x) => x.bg === 'rgb(10, 14, 16)') && cards.length >= 2 && cards.every((x) => x.cbg !== x.bg);
    check('F-A54-calm-theme-colours-every-page', !fresh.length && calm, fresh.length ? fresh[0] : JSON.stringify(seen));
  }

  // 55: the motion really runs, and it stops when the system asks for less of it
  {
    const running = await page.evaluate(() => document.getAnimations().length);
    const rctx = await browser.newContext({ reducedMotion: 'reduce' });
    const rpg = await rctx.newPage();
    await rpg.goto(base, { waitUntil: 'domcontentloaded' });
    await rpg.waitForFunction(() => window.__ready === true, null, { timeout: 8000 }).catch(() => {});
    await rpg.waitForTimeout(600);
    const quiet = await rpg.evaluate(() => document.getAnimations().length);
    await rctx.close();
    check('F-A55-motion-runs-and-stops-when-the-system-asks-for-less', running > 0 && quiet === 0, `animations running ${running}, with reduced motion ${quiet}`);
  }

  // 64: the logo is a mark with both names, the English one bigger
  {
    const logo = await page.evaluate(() => {
      const svg = document.querySelector('#brandlogo svg');
      if (!svg) return null;
      const texts = [...svg.querySelectorAll('text')].map((t) => ({ txt: t.textContent, h: t.getBBox().height }));
      return { hasPath: !!svg.querySelector('path'), texts, box: svg.getBoundingClientRect().width };
    });
    const en = logo && logo.texts.find((t) => t.txt === 'Zaynox');
    const ar = logo && logo.texts.find((t) => t.txt === 'زاينوكس');
    check('F-A64-logo-shows-both-names-with-the-english-bigger', !!(logo && logo.hasPath && en && ar && en.h > ar.h && logo.box > 100), logo ? `mark ${logo.hasPath}, en ${en && en.h.toFixed(1)}, ar ${ar && ar.h.toFixed(1)}, width ${logo.box}` : 'no logo');
  }

  // 90 + 157: the design library is ideas with a trace, not templates to copy, and the brief
  // it writes is a real file in the project
  {
    const before = errors.length;
    const info = await page.evaluate(async () => {
      await drefOpen();
      await new Promise((r) => setTimeout(r, 700));
      const b = document.getElementById('drb');
      const t = b ? b.innerText : '';
      const ideas = document.querySelectorAll('#drb > div > div').length;
      const domains = ['تطبيقات', 'مواقع', 'فيديو', 'صور'].filter((d) => t.indexOf(d) >= 0).length;
      let saved = '';
      try {
        const r = await api('/api/design/brief', { method: 'POST', body: JSON.stringify({ Project: 'demo', Save: true }) });
        saved = r && r.path ? r.path : (r && r.error ? 'ERR ' + (r.error.message || '') : 'no path');
      } catch (e) { saved = 'threw ' + e.message; }
      if (typeof drefClose === 'function') drefClose();
      return { domains, ideas, chars: t.length, saved };
    });
    const fresh = errors.slice(before);
    check('F-A90-design-library-shows-ideas-with-their-trace-and-writes-the-brief', !fresh.length && info.domains === 4 && info.ideas >= 8 && /design-brief\.md$/.test(info.saved), fresh.length ? fresh[0] : `domains ${info.domains}/4, ideas ${info.ideas}, ${info.chars} chars, brief: ${info.saved}`);
  }

  // Leaving a page while its own request is still in flight must not throw when the answer lands
  // (found in this sweep: the plan page wrote into #lr after the user had already navigated away).
  // 48/49/50 failed on Windows three times in a row here: the page was opened and navigated
  // before its first draw had finished, so the page that was already on its way replaced the
  // one the check had asked for. The check now waits for the app's own readiness signal
  // (window.__ready, set when the first draw completes) and starts on the hash the app reads
  // at load, so the two draws cannot race. When it does fail it says what was on screen.
  {
    const pg = await ctx.newPage();
    pg.setDefaultTimeout(8000);
    pg.on('pageerror', (e) => errors.push(e.message));
    const logs = [];
    pg.on('console', (m) => { if (m.type() === 'error') logs.push(m.text().slice(0, 200)); });
    let sawRequest = false, fresh = [], drew = 0, note = '', shot = '';
    try {
      await pg.goto(new URL('#plan', base).href, { waitUntil: 'domcontentloaded' });
      await pg.waitForFunction(() => window.__ready === true, null, { timeout: 8000 });
      await pg.waitForSelector('#lr', { state: 'attached', timeout: 8000 });
      await pg.evaluate(async () => { await api('/api/projects/create', { method: 'POST', body: JSON.stringify({ Name: 'midreq' }) }); });
      await pg.waitForTimeout(200);
      const before = errors.length;
      // hold the answer, then wait for the request to really leave the page before leaving it,
      // so the check can never pass (or fail) without having seen the request it is about
      await pg.route('**/api/ledger*', async (route) => { await new Promise((r) => setTimeout(r, 900)); await route.continue().catch(() => {}); });
      const reqP = pg.waitForRequest((r) => r.url().includes('/api/ledger'), { timeout: 8000 });
      await pg.evaluate(() => { PRJ = 'midreq'; ledger(); });
      await reqP;
      sawRequest = true;
      await pg.evaluate(() => go('dash'));
      await pg.waitForTimeout(1400);
      fresh = errors.slice(before);
      drew = await pg.evaluate(() => (document.getElementById('v') ? document.getElementById('v').innerText.length : 0));
      await pg.unroute('**/api/ledger*');
    } catch (e) {
      note = e.message.split('\n')[0];
      // the next Windows run must say what was on screen, not just that it timed out
      shot = path.join(out, 'midreq-failure.png');
      try { await pg.screenshot({ path: shot }); } catch {}
      let state = {};
      try {
        state = await pg.evaluate(() => ({
          url: location.href,
          ready: window.__ready === true,
          hasV: !!document.getElementById('v'),
          vText: (document.getElementById('v') ? document.getElementById('v').innerText : '').slice(0, 300),
          lr: (document.getElementById('lr') ? document.getElementById('lr').outerHTML : 'NO #lr').slice(0, 300),
          navKids: document.getElementById('nav') ? document.getElementById('nav').children.length : -1,
          hash: location.hash,
        }));
      } catch (e2) { state = { evalError: e2.message.split('\n')[0] }; }
      console.log('MIDREQ-FAILURE ' + JSON.stringify(state));
      console.log('MIDREQ-CONSOLE ' + JSON.stringify(logs.slice(0, 6)));
    } finally { await pg.close().catch(() => {}); }
    check('F-leaving-a-page-mid-request-does-not-throw', sawRequest && fresh.length === 0 && drew > 10, !sawRequest ? `setup failed, the ledger request never left the page: ${note || 'no request seen'}${shot ? ' (screenshot ' + shot + ')' : ''}` : fresh.length ? `uncaught error after navigating away mid-request: ${fresh[0]}` : 'the late answer for a page you already left is dropped: no uncaught error and the new page stays drawn');
  }


  const mob = [];
  for (const [u, vp] of [['chat', { width: 1280, height: 900 }], ['chat', { width: 390, height: 800 }]]) {
    const pg = await ctx.newPage(); await pg.setViewportSize(vp); const pe = [];
    pg.on('pageerror', (e) => pe.push(e.message));
    const resp = await pg.goto(new URL(u, base).href, { waitUntil: 'domcontentloaded' }).catch((e) => ({ status: () => 0, err: e.message }));
    await pg.waitForTimeout(1200);
    const n = await pg.evaluate(() => document.body ? document.body.innerText.length : 0);
    if (!resp || resp.status() !== 200 || pe.length || n < 10) mob.push(`${u} ${vp.width}px: status ${resp && resp.status()} errors ${pe.slice(0, 1)} text ${n}`);
    if (vp.width === 390) {
      const wide = await pg.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
      if (wide > 1) mob.push(`${u} 390px: horizontal scroll overflow ${wide}px`);
    }
    await pg.close();
  }
  check('F-sweep-mobile-chat-pages', mob.length === 0, mob.length ? mob.join(' | ') : '/chat (desktop and 390px phone width) drew with no uncaught error');
} catch (e) {
  check('F-script-error', false, `phase "${phase}": ${e.message.split('\n')[0]}`);
  try { await page.screenshot({ path: path.join(out, 'failure.png') }); } catch {}
}
check('F-no-page-errors', errors.length === 0, errors.length ? errors.slice(0, 3).join(' | ') : 'no uncaught page errors');
console.log(`SUMMARY ${report.checks.length} checks, ${failed} failed`);
try { await Promise.race([browser.close(), new Promise((r) => setTimeout(r, 5000))]); } catch {}
finish(failed ? 1 : 0);
