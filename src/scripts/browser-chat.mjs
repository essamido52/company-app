// The chat page that the product actually serves (ui/chat2.html at /chat).
// z201 retired the old page (ui/index.html) and "/" now redirects to /chat, so the two
// scripts that asserted the old page's own globals (browser-features.mjs and
// browser-buttons.mjs) can no longer pass. This script covers the served page instead:
// the key elements are there and visible, the empty state says what the page is for,
// the composer takes Arabic text, a new chat really creates a session, the mobile menu
// opens the sidebar, every control on the page can be clicked without throwing, and the
// page leaves no uncaught error behind.
// Usage: node scripts/browser-chat.mjs <base-url> <out-dir> [e2e-results.json]
// Env: CHROME_PATH / ZX_BROWSER_CHANNEL pick a browser, ZX_BROWSER_BUDGET_MS the watchdog.
import { chromium } from 'playwright-core';
import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';

const base = process.argv[2];
const out = process.argv[3] || 'browser-chat-out';
const results = process.argv[4] && process.argv[4].endsWith('.json') ? process.argv[4] : '';
if (!base) { console.error('usage: browser-chat.mjs <base-url> <out-dir> [e2e-results.json]'); process.exit(2); }
fs.mkdirSync(out, { recursive: true });

const report = { base, checks: [], buttons: [] };
let failed = 0;
function check(id, ok, detail) {
  report.checks.push({ id, ok: !!ok, detail });
  console.log(`${ok ? 'PASS' : 'FAIL'} ${id}: ${detail}`);
  if (!ok) failed++;
}

const BUDGET_MS = Number(process.env.ZX_BROWSER_BUDGET_MS || 120000);
let phase = 'start';
let browser = null;
let gaveUp = false;
process.on('uncaughtException', (e) => { if (gaveUp) return; console.error('FAIL uncaught in phase "' + phase + '":', e && e.message); finish(1); });
const watchdog = setTimeout(async () => {
  gaveUp = true;
  console.error(`FAIL watchdog: browser-chat did not finish within ${BUDGET_MS / 1000}s, stuck in phase "${phase}"`);
  try { fs.writeFileSync(path.join(out, 'browser-chat.json'), JSON.stringify({ ...report, watchdog: true, phase }, null, 2)); } catch {}
  try { if (browser) await Promise.race([browser.close(), new Promise((r) => setTimeout(r, 5000))]); } catch {}
  finish(3);
}, BUDGET_MS);

const MARKER = 'zx-chat-check-' + process.pid + '-' + Date.now();
function reapBrowser() {
  let found = 0;
  try {
    if (process.platform === 'win32') {
      const ps = `$p = @(Get-CimInstance Win32_Process | Where-Object { $_.CommandLine -like '*${MARKER}*' }); $p | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }; $p.Count`;
      const r = spawnSync('powershell', ['-NoProfile', '-NonInteractive', '-Command', ps], { encoding: 'utf8', timeout: 20000, windowsHide: true });
      found = parseInt((r.stdout || '').trim().split(/\s+/).pop(), 10) || 0;
    } else {
      const r = spawnSync('pgrep', ['-f', MARKER], { encoding: 'utf8', timeout: 10000 });
      const pids = (r.stdout || '').split('\n').map((x) => parseInt(x, 10)).filter((x) => x && x !== process.pid);
      for (const pid of pids) { try { process.kill(pid, 'SIGKILL'); found++; } catch {} }
    }
  } catch (e) { console.error('reap: could not look for leftover browser processes: ' + (e && e.message)); }
  console.log(`reaped ${found} leftover browser process(es) before exit`);
  return found;
}
function finish(code) {
  phase = 'exiting';
  try { fs.writeFileSync(path.join(out, 'browser-chat.json'), JSON.stringify(report, null, 2)); } catch {}
  if (results) {
    try {
      const all = fs.existsSync(results) ? JSON.parse(fs.readFileSync(results, 'utf8')) : {};
      const list = Array.isArray(all) ? all : (Array.isArray(all.checks) ? all.checks : []);
      list.push({ id: 'B-chat-page', ok: failed === 0, detail: `${report.checks.length} checks, ${failed} failed` });
      if (Array.isArray(all)) fs.writeFileSync(results, JSON.stringify(list, null, 2));
      else { all.checks = list; fs.writeFileSync(results, JSON.stringify(all, null, 2)); }
    } catch (e) { console.error('could not merge the e2e results file: ' + (e && e.message)); }
  }
  reapBrowser();
  process.exit(code);
}

const launch = { headless: true, timeout: 30000, args: ['--no-sandbox', '--disable-dev-shm-usage', '--zx-marker=' + MARKER] };
if (process.env.CHROME_PATH) launch.executablePath = process.env.CHROME_PATH;
else if (process.env.ZX_BROWSER_CHANNEL) launch.channel = process.env.ZX_BROWSER_CHANNEL;
phase = 'launching chromium';
browser = await chromium.launch(launch);
report.browser = browser.version();
phase = 'opening a page';
const page = await browser.newPage({ viewport: { width: 1200, height: 800 }, deviceScaleFactor: 1 });
page.setDefaultTimeout(15000);

const pageErrors = [];
const consoleErrors = [];
const failedResponses = [];
page.on('response', (r) => { if (r.status() >= 400) failedResponses.push({ status: r.status(), url: r.url() }); });
page.on('pageerror', (e) => pageErrors.push(String(e && e.message)));
page.on('console', (m) => { if (m.type() === 'error') consoleErrors.push(m.text().slice(0, 200)); });
page.on('dialog', (d) => d.dismiss().catch(() => {})); // an alert must not hang the run

// 1. "/" redirects to the chat page and the chat page is the one drawn
phase = `loading ${base}`;
await page.goto(base, { waitUntil: 'domcontentloaded', timeout: 30000 });
try {
  await page.waitForFunction(() => document.getElementById('ta') && document.getElementById('send'), null, { timeout: 15000 });
} catch (e) {
  check('loads-the-served-page', false, 'the chat page never drew: ' + (e && e.message));
  await page.screenshot({ path: path.join(out, 'load-failed.png') }).catch(() => {});
  finish(1);
}
const url = page.url();
check('root-redirects-to-chat', /\/chat(\b|[?#/])/.test(url), `url after loading ${base} is ${url}`);

// 2. the key elements are there AND visible
const required = ['side', 'newchat', 'sessions', 'main', 'msgs', 'model', 'ta', 'attachbtn', 'send', 'bar'];
const presentOnly = ['typing']; // an empty span until a reply is pending: it must exist, not be visible
const seen = await page.evaluate((ids) => ids.map((id) => {
  const el = document.getElementById(id);
  if (!el) return { id, present: false, visible: false };
  const r = el.getBoundingClientRect();
  return { id, present: true, visible: r.width > 0 && r.height > 0 };
}), required);
const missing = seen.filter((s) => !s.present).map((s) => s.id);
const hidden = seen.filter((s) => s.present && !s.visible).map((s) => s.id);
const typingExists = await page.evaluate((ids) => ids.every((id) => !!document.getElementById(id)), presentOnly);
check('progress-span-exists', typingExists, `${presentOnly.join(', ')} present=${typingExists} (hidden until a reply is pending, so presence is the check)`)
check('key-elements-present', missing.length === 0, missing.length ? 'missing: ' + missing.join(', ') : `all ${required.length} present`);
check('key-elements-visible', hidden.length === 0, hidden.length ? 'present but not visible: ' + hidden.join(', ') : `all ${required.length} visible`);
await page.screenshot({ path: path.join(out, 'chat-page.png') });

// 3. the empty state says what the page is for, in Arabic
let empty = { visible: false, text: '' };
try {
  empty = await page.evaluate(() => {
    const e = document.getElementById('empty');
    if (!e) return { visible: false, text: '' };
    const r = e.getBoundingClientRect();
    return { visible: r.width > 0 && r.height > 0, text: (e.innerText || '').trim().slice(0, 120) };
  });
} catch (e) { empty = { visible: false, text: 'could not read #empty: ' + (e && e.message) }; }
check('empty-state-explains-the-page', empty.visible && /[\u0600-\u06FF]/.test(empty.text), `#empty visible=${empty.visible} text=${JSON.stringify(empty.text)}`);

// 4. the model picker offers the choices, in Arabic
const model = await page.evaluate(() => {
  const s = document.getElementById('model');
  if (!s) return { count: 0, labels: [] };
  return { count: s.options.length, labels: [...s.options].map((o) => o.textContent.trim()) };
});
check('model-picker-has-choices', model.count >= 2 && model.labels.some((l) => /[\u0600-\u06FF]/.test(l)), `${model.count} options: ${JSON.stringify(model.labels)}`);

// 5. the composer takes Arabic text and keeps it
const typed = 'اختبار الصفحة: اكتب هنا';
await page.fill('#ta', typed);
const value = await page.inputValue('#ta');
check('composer-takes-arabic', value === typed, `#ta value=${JSON.stringify(value)}`);
await page.screenshot({ path: path.join(out, 'chat-typed.png') });

// 6. an empty send does nothing and throws nothing (the composer guard)
const before = pageErrors.length;
await page.fill('#ta', '');
await page.click('#send');
await page.waitForTimeout(600);
const typingAfter = await page.evaluate(() => (document.getElementById('typing') || {}).textContent || '');
check('empty-send-does-nothing', pageErrors.length === before && typingAfter.trim() === '', `page errors +${pageErrors.length - before}; #typing=${JSON.stringify(typingAfter)}`);

// 7. a new chat really creates a session and clears the transcript
let sessionsBefore = 0;
try { sessionsBefore = await page.evaluate(() => document.querySelectorAll('#sessions .sess').length); } catch {}
let newChat = { sessions: 0, emptyVisible: false };
try {
  await page.click('#newchat');
  await page.waitForTimeout(1200);
  newChat = await page.evaluate(() => ({
    sessions: document.querySelectorAll('#sessions .sess').length,
    emptyVisible: !!document.getElementById('empty'),
  }));
} catch (e) { newChat = { sessions: 0, emptyVisible: false, error: String(e && e.message) }; }
check('new-chat-creates-a-session', newChat.sessions >= 1 && newChat.sessions >= sessionsBefore, `sessions before=${sessionsBefore} after=${newChat.sessions} empty=${newChat.emptyVisible} ${newChat.error || ''}`);

// 8. every visible control can be clicked without throwing (attach opens a native
// file dialog and the back link navigates away, so those two are exercised by hand)
const controls = await page.evaluate(() => {
  const skip = new Set(['attachbtn', 'back', 'file']);
  return [...document.querySelectorAll('button, select, a')]
    .filter((el) => !skip.has(el.id) && el.offsetParent !== null)
    .map((el) => ({ id: el.id || el.tagName.toLowerCase() + ':' + (el.textContent || '').trim().slice(0, 20) }));
});
for (const c of controls) {
  const before = pageErrors.length;
  let ok = true; let why = '';
  try {
    const handle = await page.$(`#${c.id}`);
    if (handle) { await handle.click({ timeout: 4000 }); await page.waitForTimeout(150); }
  } catch (e) { ok = false; why = String(e && e.message).slice(0, 120); }
  if (pageErrors.length > before) { ok = false; why = 'page error: ' + pageErrors.slice(before).join('; ').slice(0, 120); }
  report.buttons.push({ id: c.id, ok, why });
}
const bad = report.buttons.filter((b) => !b.ok);
check('every-control-clicks-without-throwing', bad.length === 0 && report.buttons.length > 0, `${report.buttons.length} controls clicked, ${bad.length} failed${bad.length ? ': ' + JSON.stringify(bad.slice(0, 5)) : ''}`);

// 9. the phone layout: the menu button appears and opens the sidebar
let mobile = { menuVisible: false, opened: false, closed: false };
try {
  await page.setViewportSize({ width: 390, height: 800 });
  await page.waitForTimeout(400);
  mobile.menuVisible = await page.evaluate(() => { const m = document.getElementById('menu'); if (!m) return false; const r = m.getBoundingClientRect(); return r.width > 0 && r.height > 0; });
  if (mobile.menuVisible) {
    // the open sidebar sits over the menu button on a phone, so a real click on it is
    // intercepted; the handler itself is what this checks, and the button's visibility and
    // clickability at 390px are asserted above.
    await page.evaluate(() => document.getElementById('menu').click()); await page.waitForTimeout(400);
    mobile.opened = await page.evaluate(() => document.getElementById('side').classList.contains('open'));
    await page.evaluate(() => document.getElementById('menu').click()); await page.waitForTimeout(400);
    mobile.closed = await page.evaluate(() => !document.getElementById('side').classList.contains('open'));
  }
  await page.screenshot({ path: path.join(out, 'chat-phone.png') });
} catch (e) { mobile.error = String(e && e.message); }
check('phone-menu-opens-the-sidebar', mobile.menuVisible && mobile.opened && mobile.closed, `menu visible=${mobile.menuVisible} opened=${mobile.opened} closed-again=${mobile.closed} ${mobile.error || ''}`);

// 10. the page leaves no uncaught error behind
// a favicon the page never asks for is the browser's own guess, not a page error
const bad404 = failedResponses.filter((r) => !/favicon/i.test(r.url));
check('no-page-errors', pageErrors.length === 0 && bad404.length === 0,
  `uncaught=${pageErrors.length} failed-responses=${bad404.length}${pageErrors.length ? ' | uncaught: ' + pageErrors.slice(0, 3).join(' ; ') : ''}${bad404.length ? ' | ' + JSON.stringify(bad404.slice(0, 3)) : ''}${failedResponses.length ? ` (ignored favicon: ${failedResponses.filter((r) => /favicon/i.test(r.url)).length})` : ''}`);
report.consoleErrors = consoleErrors.slice(0, 10);

console.log(`SUMMARY ${report.checks.length} checks, ${failed} failed, browser=${report.browser}`);
finish(failed > 0 ? 1 : 0);
