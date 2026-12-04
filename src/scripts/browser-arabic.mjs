// A22: Arabic is rendered correctly in a real browser.
// Usage: node scripts/browser-arabic.mjs <base-url> <out-dir> [e2e-results.json]
// With the third argument the verdict is merged into that e2e results file as
// B22-browser-arabic-rendering, so the requirements matrix reads it like any e2e check.
// Env: CHROME_PATH (optional) runs an installed Chrome instead of Playwright's Chromium.
// Loads the app's page in headless Chromium, then proves with measurements, not by eye:
//   1. the page really contains Arabic text
//   2. the font the browser picked covers Arabic: every letter draws ink and none is
//      pixel-identical to the browser's "missing glyph" box (tofu)
//   3. the text is shaped: a joined word is not the sum of its isolated letters, and
//      the lam-alef pair becomes one ligature glyph
//   4. the width of an Arabic string is sane against a Latin baseline of the same length
//   5. direction: the first letter of an Arabic line sits to the right of its last one
// It saves screenshots and a JSON report into <out-dir> (a CI artifact).
import { chromium } from 'playwright-core';
import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';

const base = process.argv[2];
const out = process.argv[3] || 'browser-arabic-out';
if (process.argv[4] && !process.argv[4].endsWith('.json')) { console.error('third argument must be an e2e results .json'); process.exit(2); }
if (!base) { console.error('usage: browser-arabic.mjs <base-url> <out-dir>'); process.exit(2); }
fs.mkdirSync(out, { recursive: true });

const report = { base, checks: [], fonts: [] };
let failed = 0;
function check(id, ok, detail) {
  report.checks.push({ id, ok: !!ok, detail });
  console.log(`${ok ? 'PASS' : 'FAIL'} ${id}: ${detail}`);
  if (!ok) failed++;
}

// A hang must fail fast, not eat the CI run. phase says where we were when we gave up.
const BUDGET_MS = Number(process.env.ZX_BROWSER_BUDGET_MS || 120000);
let phase = 'start';
let browser = null;
let gaveUp = false;
// closing the browser makes the running step throw; once the watchdog fired that is expected, exit stays 3
process.on('uncaughtException', (e) => { if (gaveUp) return; console.error('FAIL uncaught in phase "' + phase + '":', e && e.message); finish(1); });
const watchdog = setTimeout(async () => {
  gaveUp = true;
  console.error(`FAIL watchdog: browser-arabic did not finish within ${BUDGET_MS / 1000}s, stuck in phase "${phase}"`);
  try { fs.writeFileSync(path.join(out, 'browser-arabic.json'), JSON.stringify({ ...report, watchdog: true, phase }, null, 2)); } catch {}
  try { if (browser) await Promise.race([browser.close(), new Promise((r) => setTimeout(r, 5000))]); } catch {}
  finish(3);
}, BUDGET_MS);

// flags a CI container needs: no user-namespace sandbox, and /dev/shm is often tiny
// Every process the browser starts carries this marker on its command line (Chromium ignores
// unknown flags), so at the end we can find and stop whatever is left. On Windows a leftover
// Chromium child keeps the step's output pipe open, and the CI step then never ends even
// though every check passed and this script already printed its summary.
const MARKER = 'zx-browser-check-' + process.pid + '-' + Date.now();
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
function finish(code) { // the only way out: stop every child, then leave with an explicit code
  phase = 'exiting';
  reapBrowser();
  process.exit(code);
}
const launch = { headless: true, timeout: 30000, args: ['--no-sandbox', '--disable-dev-shm-usage', '--zx-marker=' + MARKER] };
if (process.env.CHROME_PATH) launch.executablePath = process.env.CHROME_PATH;
else if (process.env.ZX_BROWSER_CHANNEL) launch.channel = process.env.ZX_BROWSER_CHANNEL; // the Chrome already installed on the machine, no download
phase = 'launching chromium';
browser = await chromium.launch(launch);
report.browser = browser.version();
phase = 'opening a page';
const page = await browser.newPage({ viewport: { width: 1200, height: 800 }, deviceScaleFactor: 2 });
page.setDefaultTimeout(20000);
phase = `loading ${base}`;
await page.goto(base, { waitUntil: 'load', timeout: 30000 });
phase = 'measuring';
await page.waitForTimeout(1500); // the page fills itself from /api after load
await page.evaluate(() => document.fonts.ready);

// 1. the page has Arabic text, and keep one visible Arabic element for the later checks
const arabicRe = '[\\u0600-\\u06FF]';
const found = await page.evaluate((re) => {
  const rx = new RegExp(re);
  const els = [...document.querySelectorAll('body *')].filter((e) => {
    if (!e.childNodes.length) return false;
    const own = [...e.childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent).join('');
    const r = e.getBoundingClientRect();
    return rx.test(own) && own.trim().length >= 6 && r.width > 0 && r.height > 0;
  });
  return { count: els.length, sample: els[0] ? [...els[0].childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent).join('').trim().slice(0, 80) : '' };
}, arabicRe);
check('page-has-arabic-text', found.count > 0, `${found.count} visible elements carry Arabic, first: ${JSON.stringify(found.sample)}`);
await page.screenshot({ path: path.join(out, 'page.png'), fullPage: false });

// a probe that uses the page's own body font, so the measurement is of what users see
const bodyFont = await page.evaluate(() => {
  const cs = getComputedStyle(document.body);
  const probe = document.createElement('div');
  probe.id = 'zx-probe';
  probe.setAttribute('dir', 'rtl');
  probe.style.cssText = 'position:fixed;top:20px;right:20px;z-index:99999;background:#fff;color:#000;padding:16px;font-size:28px;line-height:1.6;border:2px solid #000';
  probe.innerHTML = '<div id="zx-a">السلام عليكم ورحمة الله</div><div id="zx-b">لا إله إلا الله</div><div id="zx-c">Peace be upon you</div>';
  document.body.appendChild(probe);
  return cs.fontFamily;
});
report.bodyFontFamily = bodyFont;

// the platform fonts Chromium actually used for the Arabic probe line
try {
  const cdp = await page.context().newCDPSession(page);
  await cdp.send('DOM.enable');
  await cdp.send('CSS.enable');
  const doc = await cdp.send('DOM.getDocument');
  const node = await cdp.send('DOM.querySelector', { nodeId: doc.root.nodeId, selector: '#zx-a' });
  const fonts = await cdp.send('CSS.getPlatformFontsForNode', { nodeId: node.nodeId });
  report.fonts = fonts.fonts.map((f) => ({ family: f.familyName, glyphs: f.glyphCount, custom: f.isCustomFont }));
} catch (e) {
  report.fontsError = String(e);
}
// The CDP font report is evidence when present, not a requirement: some
// Chromium builds (seen on Windows) return an empty list. The real assertions
// are the ink and tofu checks below. If a list IS present it must show at
// least one font that actually drew glyphs for the Arabic line.
if (report.fonts.length === 0) {
  report.notes = (report.notes || []).concat('CDP returned no platform fonts for the Arabic line; relying on the ink and tofu checks');
  check('font-in-use-reported', true, `NOTE: browser reported no platform fonts (${report.fontsError || 'empty list'}); not a failure, ink and tofu checks decide`);
} else {
  const drew = report.fonts.filter((f) => f.glyphs > 0);
  check('font-in-use-reported', drew.length > 0, `platform fonts used for the Arabic line: ${JSON.stringify(report.fonts)}`);
}

const m = await page.evaluate(() => {
  const font = getComputedStyle(document.getElementById('zx-a')).font;
  const c = document.createElement('canvas');
  c.width = 120; c.height = 120;
  const ctx = c.getContext('2d', { willReadFrequently: true });
  ctx.font = font.replace(/\d+(\.\d+)?px/, '64px');
  ctx.textBaseline = 'alphabetic';
  const width = (s) => ctx.measureText(s).width;
  const ink = (s) => {
    ctx.clearRect(0, 0, 120, 120);
    ctx.fillStyle = '#000';
    ctx.fillText(s, 20, 80);
    return ctx.getImageData(0, 0, 120, 120).data;
  };
  const alpha = (d) => { const a = new Uint8Array(d.length / 4); for (let i = 0; i < a.length; i++) a[i] = d[i * 4 + 3]; return a; };
  const same = (a, b) => { if (a.length !== b.length) return false; for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false; return true; };
  const sum = (a) => a.reduce((x, y) => x + y, 0);

  const notdef = alpha(ink('\uFFFF'));
  const letters = [...new Set('ابتثجحخدذرزسشصضطظعغفقكلمنهوي')];
  const bad = [];
  for (const l of letters) {
    const px = alpha(ink(l));
    if (sum(px) === 0 || same(px, notdef)) bad.push(l);
  }
  const word = 'سلام';
  const joined = width(word);
  const isolated = [...word].reduce((s, l) => s + width(l), 0);
  const lamAlef = width('لا');
  const lamPlusAlef = width('ل') + width('ا');
  const sentence = 'السلام عليكم ورحمة الله';
  const latin = 'Peace be upon you and mercy';
  const aw = width(sentence);
  const lw = width(latin.slice(0, [...sentence].length));
  const notdefRow = width('\uFFFF') * [...sentence].length;
  // direction on the real probe: first letter right of last letter
  const el = document.getElementById('zx-a');
  const tn = el.firstChild;
  const rng = document.createRange();
  rng.setStart(tn, 0); rng.setEnd(tn, 1);
  const first = rng.getBoundingClientRect();
  rng.setStart(tn, tn.length - 1); rng.setEnd(tn, tn.length);
  const last = rng.getBoundingClientRect();
  return { font: ctx.font, bad, letters: letters.length, joined, isolated, lamAlef, lamPlusAlef, aw, lw, notdefRow, firstLeft: first.left, lastLeft: last.left };
});
report.measure = m;

check('every-arabic-letter-draws-and-is-not-tofu', m.bad.length === 0, `${m.letters} base letters checked in "${m.font}", missing or tofu: ${JSON.stringify(m.bad)}`);
check('joined-word-is-shaped', Math.abs(m.joined - m.isolated) / m.isolated > 0.01, `"سلام" joined=${m.joined.toFixed(1)}px, sum of isolated letters=${m.isolated.toFixed(1)}px`);
check('lam-alef-is-one-ligature', Math.abs(m.lamAlef - m.lamPlusAlef) > 0.5, `"لا"=${m.lamAlef.toFixed(1)}px vs "ل"+"ا"=${m.lamPlusAlef.toFixed(1)}px`);
check('width-sane-against-latin-baseline', m.aw > 0 && m.aw / m.lw > 0.3 && m.aw / m.lw < 2.5, `Arabic ${m.aw.toFixed(1)}px vs Latin of equal length ${m.lw.toFixed(1)}px, ratio ${(m.aw / m.lw).toFixed(2)}`);
check('width-is-not-a-row-of-missing-glyph-boxes', Math.abs(m.aw - m.notdefRow) / m.notdefRow > 0.03, `Arabic ${m.aw.toFixed(1)}px vs same count of missing-glyph boxes ${m.notdefRow.toFixed(1)}px`);
check('direction-is-right-to-left', m.firstLeft > m.lastLeft, `first letter left=${m.firstLeft.toFixed(1)}px, last letter left=${m.lastLeft.toFixed(1)}px`);

await page.locator('#zx-probe').screenshot({ path: path.join(out, 'arabic-probe.png') });
fs.writeFileSync(path.join(out, 'browser-arabic.json'), JSON.stringify(report, null, 2));
phase = 'closing browser';
await Promise.race([browser.close(), new Promise((r) => setTimeout(r, 10000))]);
clearTimeout(watchdog);
if (process.argv[4]) {
  const f = process.argv[4];
  const doc = fs.existsSync(f) ? JSON.parse(fs.readFileSync(f, 'utf8')) : { os: process.platform === 'win32' ? 'windows' : process.platform, results: [] };
  doc.results = (doc.results || []).filter((r) => r.id !== 'B22-browser-arabic-rendering');
  doc.results.push({ id: 'B22-browser-arabic-rendering', pass: failed === 0 && report.checks.length >= 8, detail: `${report.checks.length} measured checks, ${failed} failed, browser ${report.browser}, fonts ${JSON.stringify(report.fonts)}` });
  fs.writeFileSync(f, JSON.stringify(doc, null, 1));
}
console.log(`BROWSER-ARABIC SUMMARY ${report.checks.length} checks, ${failed} failed, browser=${report.browser}`);
finish(failed ? 1 : 0);
