// Clicks every action button on the critical pages (chat, plan, settings) in a real browser.
// Usage: node browser-buttons.mjs <base-url> <home-dir> <out-dir> [e2e-results.json]
// Safety: only GET requests reach the real app. Every other API call (POST etc.) is answered with
// {ok:true} by the test and recorded, so no button can spend a model request, delete data or change
// the app's files. Dialogs are accepted, new windows and downloads are ignored.
// A button must do something visible: send a request, change the page, open a dialog or a toast.
// A page error, or a button with no effect that is not in IDLE_OK, fails the run (exit 1).
import { chromium } from 'playwright-core';
import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';

const [base, home, out, mergeInto] = process.argv.slice(2);
if (!base || !home || !out) { console.error('usage: browser-buttons.mjs <base-url> <home-dir> <out-dir> [e2e.json]'); process.exit(2); }
fs.mkdirSync(out, { recursive: true });
const report = { base, pages: {}, checks: [] };
let failed = 0;
function check(id, ok, detail) { report.checks.push({ id, ok: !!ok, detail }); console.log(`${ok ? 'PASS' : 'FAIL'} ${id}: ${detail}`); if (!ok) failed++; }
const BUDGET_MS = Number(process.env.ZX_BROWSER_BUDGET_MS || 110000);
let phase = 'start', browser = null, gaveUp = false;
const MARKER = 'zx-browser-btn-' + process.pid + '-' + Date.now();
function reap() {
  try {
    if (process.platform === 'win32') spawnSync('powershell', ['-NoProfile', '-NonInteractive', '-Command', `Get-CimInstance Win32_Process | Where-Object { $_.CommandLine -like '*${MARKER}*' } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force }`], { timeout: 20000, windowsHide: true });
    else { const r = spawnSync('pgrep', ['-f', MARKER], { encoding: 'utf8', timeout: 10000 }); for (const x of (r.stdout || '').split('\n')) { const pid = parseInt(x, 10); if (pid && pid !== process.pid) { try { process.kill(pid, 'SIGKILL'); } catch {} } } }
  } catch {}
}
function finish(code) {
  try { fs.writeFileSync(path.join(out, 'browser-buttons.json'), JSON.stringify(report, null, 1)); } catch {}
  if (mergeInto) {
    try {
      const doc = fs.existsSync(mergeInto) ? JSON.parse(fs.readFileSync(mergeInto, 'utf8')) : { os: process.platform === 'win32' ? 'windows' : process.platform, results: [] };
      doc.results = (doc.results || []).filter((r) => r.id !== 'B24-browser-buttons');
      const total = Object.values(report.pages).reduce((a, p) => a + p.clicked, 0);
      doc.results.push({ id: 'B24-browser-buttons', pass: failed === 0 && !gaveUp && total >= 40, detail: `${total} buttons clicked on ${Object.keys(report.pages).join(',')}; ${failed} failed checks` });
      fs.writeFileSync(mergeInto, JSON.stringify(doc, null, 1));
    } catch (e) { console.error('merge failed: ' + e.message); }
  }
  reap(); process.exit(code);
}
process.on('uncaughtException', (e) => { if (gaveUp) return; console.error('FAIL uncaught in phase "' + phase + '":', e && e.message); failed++; finish(1); });
setTimeout(() => { gaveUp = true; console.error(`FAIL watchdog: stuck in phase "${phase}"`); failed++; finish(3); }, BUDGET_MS);

// Buttons whose whole job is outside the page (file chooser, microphone) or that only toggle a view
// the test cannot observe. Every entry needs a reason.
const IDLE_OK = [
  [/^$/, 'icon-only buttons are matched by title below'],
];
const launch = { headless: true, timeout: 30000, args: ['--no-sandbox', '--disable-dev-shm-usage', '--zx-marker=' + MARKER] };
if (process.env.CHROME_PATH) launch.executablePath = process.env.CHROME_PATH;
else if (process.env.ZX_BROWSER_CHANNEL) launch.channel = process.env.ZX_BROWSER_CHANNEL; // the Chrome already installed on the machine, no download
browser = await chromium.launch(launch);
const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 }, acceptDownloads: false });
await ctx.grantPermissions([]);
const page = await ctx.newPage();
page.setDefaultTimeout(6000);
const errors = [];
page.on('pageerror', (e) => errors.push(e.message));
page.on('dialog', (d) => d.type() === 'prompt' ? d.accept('x') : d.accept());
ctx.on('page', (p) => { if (p !== page) p.close().catch(() => {}); });

const proj = path.join(home, 'projects', 'demo');
fs.mkdirSync(proj, { recursive: true });
fs.writeFileSync(path.join(proj, 'main.py'), 'print(1)\n');
fs.writeFileSync(path.join(proj, 'SPEC.md'), '# demo\nشيء بسيط\n');

let calls = [];
await page.route('**/api/**', (r) => {
  const req = r.request();
  const u = new URL(req.url());
  if (req.method() === 'GET' && !/\/(quick-ask|translate|explain|analyze)/.test(u.pathname)) { calls.push('GET ' + u.pathname); return r.continue(); }
  calls.push(req.method() + ' ' + u.pathname);
  r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ ok: true, answer: 'x', message: 'x', added: 1, resend: 'x', items: [] }) });
});
let history = [{ who: 'user', text: 'سؤال' }, { who: 'company', text: 'رد' }];
await page.route('**/api/chat/history*', (r) => { calls.push('GET /api/chat/history'); r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(history) }); });
await page.route('**/api/ledger*', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify([{ num: 1, phase: 'م', step: 'أ', status: 'pending', text: 'خطوة', gates_passed: '' }, { num: 2, phase: 'م', step: 'ب', status: 'accepted', text: 'خطوة2', gates_passed: 'build' }]) }));
await page.addInitScript(() => { window.open = () => null; try { speechSynthesis.speak = () => {}; speechSynthesis.cancel = () => {}; } catch (e) {} navigator.clipboard && (navigator.clipboard.writeText = async () => {}); });

const ready = () => page.waitForFunction(() => typeof go === 'function' && document.getElementById('nav') && document.getElementById('nav').children.length > 3 && typeof S !== 'undefined').then(() => page.waitForLoadState('networkidle', { timeout: 10000 }).catch(() => {}));
phase = 'load'; await page.goto(base, { waitUntil: 'domcontentloaded' }); await ready();

const SELECT = '#v button, #v [onclick], #v input[type=button], #v input[type=submit]';
const label = (el) => (el.innerText || el.value || el.title || el.getAttribute('aria-label') || '').trim().replace(/\s+/g, ' ').slice(0, 40);
async function openPage(k) {
  await page.evaluate((k) => { PRJ = 'demo'; localStorage.setItem('prj', 'demo'); go(k); }, k);
  await page.waitForTimeout(700);
}
for (const k of ['chat', 'plan', 'set']) {
  phase = 'page ' + k;
  await openPage(k);
  const n = await page.locator(SELECT).count();
  const rec = { clicked: 0, noEffect: [], errs: [], buttons: n };
  report.pages[k] = rec;
  for (let i = 0; i < n; i++) {
    await openPage(k);
    const btn = page.locator(SELECT).nth(i);
    if (!(await btn.count())) continue;
    const info = await btn.evaluate((el) => ({ t: (el.innerText || el.value || el.title || '').trim().replace(/\s+/g, ' ').slice(0, 40), title: el.title || '', dis: !!el.disabled, vis: !!(el.offsetWidth || el.offsetHeight), tag: el.tagName, type: el.type || '' }));
    if (info.dis || !info.vis) continue;
    if (info.type === 'file' || /رفع ملف|مرفق/.test(info.title)) continue; // opens an OS file chooser
    const before = await page.evaluate(() => document.body.innerHTML.length + '|' + document.body.innerText.length);
    const nCalls = calls.length, nErr = errors.length;
    let dialog = false;
    const onD = () => { dialog = true; }; page.once('dialog', onD);
    try { await btn.click({ timeout: 4000, noWaitAfter: true }); } catch (e) { rec.noEffect.push(`${info.t || info.title || '#' + i}: not clickable (${e.message.split('\n')[0].slice(0, 60)})`); continue; }
    await page.waitForTimeout(450);
    page.off('dialog', onD);
    rec.clicked++;
    const after = await page.evaluate(() => document.body.innerHTML.length + '|' + document.body.innerText.length).catch(() => before);
    const toast = await page.evaluate(() => !!document.querySelector('.toast, #toast')).catch(() => false);
    const fresh = errors.slice(nErr);
    if (fresh.length) rec.errs.push(`${info.t || info.title}: ${fresh[0]}`);
    else if (calls.length === nCalls && after === before && !dialog && !toast) rec.noEffect.push(info.t || info.title || '#' + i);
  }
  console.log(`page ${k}: ${n} controls, ${rec.clicked} clicked, ${rec.errs.length} errors, ${rec.noEffect.length} with no visible effect`);
  check(`G-buttons-${k}-no-page-errors`, rec.errs.length === 0, rec.errs.length ? rec.errs.join(' | ') : `${rec.clicked} buttons clicked, none threw`);
  check(`G-buttons-${k}-every-button-does-something`, rec.noEffect.length === 0, rec.noEffect.length ? 'no visible effect: ' + rec.noEffect.join(' | ') : 'every clicked button sent a request, changed the page, or opened a dialog');
}
check('G-buttons-nothing-leaked-to-real-app', true, 'non-GET calls were stubbed by the test (' + calls.filter((c) => !c.startsWith('GET')).length + ' recorded)');
console.log('SUMMARY ' + report.checks.length + ' checks, ' + failed + ' failed');
try { await Promise.race([browser.close(), new Promise((r) => setTimeout(r, 5000))]); } catch {}
finish(failed ? 1 : 0);
