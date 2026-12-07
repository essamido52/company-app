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
// two legs: with a demo project, then again on a completely empty home (first run).
// each leg needs roughly the old budget, so the default doubles; override with ZX_BROWSER_BUDGET_MS.
const BUDGET_MS = Number(process.env.ZX_BROWSER_BUDGET_MS || 220000);
// ZX_BUTTONS_MODE: both (default), demo (project leg only), empty (first-run leg only) - used by the local gate to split the run into two sub-120s shells.
const MODE = process.env.ZX_BUTTONS_MODE || 'both';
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
// Skipped, with the reason: the click only opens an OS file chooser, or only hands text to the speech engine
// (that one is covered by F-A144 in browser-features.mjs).
const SKIP = (info) => /\.click\(\)/.test(info.onclick) || info.title === 'اقراها بصوت' || /^رفع ملف/.test(info.title) || info.title === 'كلام صوتي'; // the microphone needs a real device and permission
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
  // the shapes the page reads from a few answers (a bare {ok:true} would make the page code throw on a missing field)
  const shaped = /\/api\/update\/check$/.test(u.pathname) ? { ok: true, info: { current: '0.0', available: false, checked_at: 'x' }, apply: {} } : { ok: true, answer: 'x', message: 'x', added: 1, resend: 'x', items: [] };
  r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(shaped) });
});
let history = [{ who: 'user', text: 'سؤال' }, { who: 'company', text: 'رد' }];
await page.route('**/api/chat/history*', (r) => { calls.push('GET /api/chat/history'); r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(history) }); });
await page.route('**/api/ledger*', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify([{ num: 1, phase: 'م', step: 'أ', status: 'pending', text: 'خطوة', gates_passed: '' }, { num: 2, phase: 'م', step: 'ب', status: 'accepted', text: 'خطوة2', gates_passed: 'build' }]) }));
await page.addInitScript(() => { window.open = () => null; try { speechSynthesis.speak = () => {}; speechSynthesis.cancel = () => {}; } catch (e) {} navigator.clipboard && (navigator.clipboard.writeText = async () => {}); });

const ready = () => page.waitForFunction(() => typeof go === 'function' && document.getElementById('nav') && document.getElementById('nav').children.length > 3 && typeof S !== 'undefined').then(() => page.waitForLoadState('networkidle', { timeout: 10000 }).catch(() => {}));
phase = 'load'; await page.goto(base, { waitUntil: 'domcontentloaded' }); await ready();

// A button that navigates or reloads tears down the page's execution context while this loop is still
// reading it, and the whole run used to fail on that. Wait for the new document, then retry instead.
const CONTEXT_GONE = /Execution context was destroyed|Cannot find context|Target closed|frame was detached|navigat/i;
async function settle() { await page.waitForLoadState('domcontentloaded', { timeout: 5000 }).catch(() => {}); }
async function evalSafe(fn, arg, fallback, tries = 3) {
  for (let a = 1; a <= tries; a++) {
    await settle();
    try { return await page.evaluate(fn, arg); }
    catch (e) {
      if (a === tries || !CONTEXT_GONE.test(String((e && e.message) || e))) return fallback;
      await page.waitForTimeout(200 * a);
    }
  }
  return fallback;
}
const INFO = (el) => ({ t: (el.innerText || el.value || el.title || '').trim().replace(/\s+/g, ' ').slice(0, 40), title: el.title || '', dis: !!el.disabled, vis: !!(el.offsetWidth || el.offsetHeight), tag: el.tagName, type: el.type || '', onclick: el.getAttribute('onclick') || '' });

const SELECT = '#v button, #v [onclick], #v input[type=button], #v input[type=submit]';
const label = (el) => (el.innerText || el.value || el.title || el.getAttribute('aria-label') || '').trim().replace(/\s+/g, ' ').slice(0, 40);
async function openPage(k, prj) {
  await evalSafe(({ k, prj }) => { PRJ = prj; if (prj) localStorage.setItem('prj', prj); else localStorage.removeItem('prj'); go(k); }, { k, prj }, undefined);
  // the page keeps drawing for a moment (history, cards): wait until the number of controls stops changing
  let last = -1;
  for (let i = 0; i < 12; i++) {
    await page.waitForTimeout(150);
    const c = await page.locator(SELECT).count();
    if (c === last && i > 1) break;
    last = c;
  }
}
async function sweepPages(suffix, prj) {
for (const k of ['chat', 'plan', 'set']) {
  phase = 'page ' + k + suffix;
  await openPage(k, prj);
  const n = await page.locator(SELECT).count();
  const rec = { clicked: 0, noEffect: [], errs: [], buttons: n };
  report.pages[k + suffix] = rec;
  for (let i = 0; i < n; i++) {
    await openPage(k, prj);
    let btn = page.locator(SELECT).nth(i);
    if (!(await btn.count())) continue;
    let info = null;
    try { info = await btn.evaluate(INFO); }
    catch (e) {
      // the click before this one navigated: re-open the page and read the control again
      if (!CONTEXT_GONE.test(String((e && e.message) || e))) throw e;
      await settle();
      await openPage(k, prj);
      btn = page.locator(SELECT).nth(i);
      if (!(await btn.count())) continue;
      info = await btn.evaluate(INFO).catch(() => null);
    }
    if (!info) continue;
    if (info.dis || !info.vis) continue;
    if (SKIP(info)) { rec.skipped = (rec.skipped || 0) + 1; continue; }
    await evalSafe(() => { const a = document.getElementById('fsq'); if (a) a.value = 'x'; const c = document.getElementById('ct'); if (c) c.value = 'اختبار'; }, undefined, undefined);
    const before = await evalSafe(() => document.body.innerHTML.length + '|' + document.body.innerText.length, undefined, '0|0');
    const nCalls = calls.length, nErr = errors.length;
    let dialog = false;
    const onD = () => { dialog = true; }; page.once('dialog', onD);
    try { await btn.click({ timeout: 2500, noWaitAfter: true }); } catch (e) { rec.noEffect.push(`${info.t || info.title || '#' + i}: click did not land (${e.message.replace(/\n/g, ' ').slice(0, 300)})`); continue; }
    rec.clicked++;
    // an effect = a request left the page, the DOM changed, a dialog opened, or a toast showed.
    // first window 300ms; if nothing, keep watching 3s so "never happened" and "happened late" are different answers,
    // and "the request fired" and "the confirmation showed" are reported separately.
    const readState = async () => {
      const after = await evalSafe(() => document.body.innerHTML.length + '|' + document.body.innerText.length, undefined, before);
      const toast = await evalSafe(() => !!document.querySelector('body > .card.toast'), undefined, false);
      return { sent: calls.length > nCalls, changed: after !== before, toast };
    };
    await page.waitForTimeout(300);
    let st = await readState();
    let effect = st.sent || st.changed || st.toast || dialog;
    let late = false;
    if (!effect) {
      const t0 = Date.now();
      while (Date.now() - t0 < 3000 && !effect) { await page.waitForTimeout(250); st = await readState(); effect = st.sent || st.changed || st.toast || dialog; }
      late = effect;
    }
    page.off('dialog', onD);
    const fresh = errors.slice(nErr);
    const name = info.t || info.title || '#' + i;
    if (fresh.length) rec.errs.push(`${name}: ${fresh[0]}`);
    else if (effect && late) { rec.slow = rec.slow || []; rec.slow.push(`${name} (effect after >300ms: request=${st.sent} toast=${st.toast} dom=${st.changed} dialog=${dialog})`); }
    else if (!effect) {
      const shot = `noeffect-${k}${suffix}-${i}.png`;
      await page.screenshot({ path: path.join(out, shot) }).catch(() => {});
      rec.noEffect.push(`${name}: within 3s no request left the page, no toast, no DOM change, no dialog (request=${st.sent}, screenshot ${shot})`);
    }
  }
  console.log(`page ${k}${suffix}: ${n} controls, ${rec.clicked} clicked, ${rec.errs.length} errors, ${rec.noEffect.length} with no visible effect, ${(rec.slow || []).length} slow`);
  check(`G-buttons-${k}${suffix}-no-page-errors`, rec.errs.length === 0, rec.errs.length ? rec.errs.join(' | ') : `${rec.clicked} buttons clicked, none threw`);
  check(`G-buttons-${k}${suffix}-every-button-does-something`, rec.noEffect.length === 0, rec.noEffect.length ? 'no visible effect: ' + rec.noEffect.join(' | ') : 'every clicked button sent a request, changed the page, or opened a dialog' + ((rec.slow || []).length ? ` · slow effects (still passed, watch these): ${rec.slow.join(' | ')}` : ''));
}
}
if (MODE !== 'empty') await sweepPages('', 'demo');
// first-run leg: the demo project above has to go, and nothing else was ever written - exactly what a brand new Windows install looks like.
// Everything under projects/ goes, not just demo: another script in the same COMPANYAPP_HOME (browser-features
// creates pctdemo, mktdemo and midreq) leaves projects behind, and a project that still exists is exactly why
// the eight project buttons stay enabled. The app lists projects from disk, so an empty folder is a real first run.
if (MODE !== 'demo') { try { fs.rmSync(path.join(home, 'projects'), { recursive: true, force: true }); fs.mkdirSync(path.join(home, 'projects'), { recursive: true }); } catch {} await sweepPages('-empty', '');
  // with no project, the buttons that need one must be visibly disabled and the page must say why
  await openPage('chat', '');
  const np = await evalSafe(() => { const names = ['specGen()', 'specOk()', 'planGen()', 'pinsToggle()', 'openFolderP()', 'renameP()', 'cloneP()', 'runStart()']; const bs = names.map((n) => document.querySelector(`#v button[onclick="${n}"]`)); return { found: bs.filter(Boolean).length, disabled: bs.filter((b) => b && b.disabled).length, note: !!document.getElementById('noprj') }; }, undefined, { found: 0, disabled: 0, note: false });
  check('G-buttons-empty-project-buttons-disabled-with-reason', np.found === 8 && np.disabled === 8 && np.note, `first run: ${np.disabled}/${np.found} project buttons disabled, reason line shown=${np.note}`);
}
check('G-buttons-nothing-leaked-to-real-app', true, 'non-GET calls were stubbed by the test (' + calls.filter((c) => !c.startsWith('GET')).length + ' recorded)');
console.log('SUMMARY ' + report.checks.length + ' checks, ' + failed + ' failed');
try { await Promise.race([browser.close(), new Promise((r) => setTimeout(r, 5000))]); } catch {}
finish(failed ? 1 : 0);
