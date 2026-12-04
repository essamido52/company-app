package app

// Code-quality benchmark v2: every working model gets real multi-file project tasks
// (bug fixing, implementing features, refactoring, algorithms). Its code runs against
// hidden tests with node --test, it gets a second attempt with the failure output, and
// the ranking uses pass rate + attempts + speed. A real result beats the name-based guess.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type BenchRes struct {
	Passed  int        `json:"passed"`
	Total   int        `json:"total"`
	Score   float64    `json:"score,omitempty"` // 0.6 ladder progress + 0.4 per-dimension composite
	Tries   int        `json:"tries,omitempty"`
	Tasks   string     `json:"tasks"` // e.g. "r1:ok r2:ok3 r10:wrong fallback-med:ok"
	When    string     `json:"when"`
	MS      int        `json:"ms"`
	Dims    *BenchDims `json:"dims,omitempty"`
	Level   int        `json:"level,omitempty"`    // difficulty level this result was measured at
	TopRung int        `json:"top_rung,omitempty"` // highest ladder rung fully solved (10 = upper-medium)
}

// benchRate is the effective pass rate, migrating old v1 results that have no Score.
func benchRate(b BenchRes) float64 {
	if b.Score > 0 {
		return b.Score
	}
	if b.Total > 0 {
		return float64(b.Passed) / float64(b.Total)
	}
	return 0
}

type benchTask2 struct {
	ID        string
	Kind      string            // "code" (default) or "reason" (answer text checked, no node)
	Rung      int               // ladder position 1..10, negative for fallback tests
	LevelName string            // explicit difficulty label shown in the UI
	Answer    string            // expected answer for reason tasks
	Prompt    string            // what to do
	Files     map[string]string // starter project, shown to the model
	Visible   map[string]string // visible tests, shown to the model
	Hidden    map[string]string // hidden tests, written only at eval time
	Ref       map[string]string // reference solution, used by regression tests only
	ReqFiles  []string          // files the model must deliver (requirement match)
	ReqExport []string          // exported symbols the model must deliver
}

var unsafeRe = regexp.MustCompile(`child_process|require\(\s*['"](fs|net|http|https|os|dns|worker_threads|cluster)['"]|process\.(exit|kill|env)|eval\(|new Function|fetch\(|XMLHttpRequest`)
var benchPathRe = regexp.MustCompile(`^src/[A-Za-z0-9_./-]+$`)
var tapPassRe = regexp.MustCompile(`(?m)^# pass (\d+)`)
var tapFailRe = regexp.MustCompile(`(?m)^# fail (\d+)`)
var tapLineRe = regexp.MustCompile(`(?m)^(not ok|ok) \d+ - `)

func parseTap(out string) (pass, fail int, ok bool) {
	m := tapPassRe.FindStringSubmatch(out)
	if m == nil {
		// long output gets truncated before the summary: count top-level TAP lines
		ms := tapLineRe.FindAllStringSubmatch(out, -1)
		if ms == nil {
			return 0, 0, false
		}
		for _, x := range ms {
			if x[1] == "ok" {
				pass++
			} else {
				fail++
			}
		}
		return pass, fail, true
	}
	fmt.Sscanf(m[1], "%d", &pass)
	if f := tapFailRe.FindStringSubmatch(out); f != nil {
		fmt.Sscanf(f[1], "%d", &fail)
	}
	return pass, fail, true
}

var bench2Tasks = []benchTask2{
	{
		ID:     "jsonl",
		Prompt: `الملف src/parser.js فيه function parseJSONL(text) المفروض بتحوّل نص JSON Lines لكائن {rows, errors}. فيها bugs: بتلاقي آخر سطر لو مفيش newline في الآخر، وبترمي exception على أول سطر غلط بدل ما تجمّعه في errors وتكمل، والأسطر الفاضية أو اللي فيها مسافات بس لازم تتخطى، وأسطر CRLF لازم تشتغل. errors عناصرها بالشكل {line: رقم السطر من 1, message: نص الخطأ}. صلّح الـbugs من غير ما تغيّر الـAPI.`,
		Files: map[string]string{
			"package.json": `{"name":"bench-jsonl","type":"commonjs"}` + "\n",
			"src/parser.js": `// parseJSONL(text): بتحوّل نص JSON Lines لكائن {rows, errors}
function parseJSONL(text) {
  const lines = text.split('\n');
  const rows = [];
  const errors = [];
  for (let i = 0; i < lines.length - 1; i++) {
    const line = lines[i];
    if (line === '') continue;
    try {
      rows.push(JSON.parse(line));
    } catch (e) {
      throw e;
    }
  }
  return { rows, errors };
}
module.exports = { parseJSONL };
`,
		},
		Visible: map[string]string{
			"test/visible.test.js": `const test = require('node:test');
const assert = require('assert');
const { parseJSONL } = require('../src/parser.js');
test('two valid lines', () => {
  const r = parseJSONL('{"a":1}\n{"b":2}\n');
  assert.strictEqual(r.rows.length, 2);
});
test('returns an errors array', () => {
  const r = parseJSONL('{"a":1}\n');
  assert.ok(Array.isArray(r.errors));
});
`,
		},
		Hidden: map[string]string{
			"test/hidden.test.js": `const test = require('node:test');
const assert = require('assert');
const { parseJSONL } = require('../src/parser.js');
test('last line without trailing newline is parsed', () => {
  const r = parseJSONL('{"a":1}\n{"b":2}');
  assert.strictEqual(r.rows.length, 2);
  assert.strictEqual(r.errors.length, 0);
  assert.deepStrictEqual(r.rows[1], { b: 2 });
});
test('invalid lines are collected, not thrown', () => {
  const r = parseJSONL('{"a":1}\nnot-json\n{"b":2}\n');
  assert.strictEqual(r.rows.length, 2);
  assert.strictEqual(r.errors.length, 1);
  assert.strictEqual(r.errors[0].line, 2);
  assert.ok(typeof r.errors[0].message === 'string');
});
test('blank and whitespace-only lines are skipped', () => {
  const r = parseJSONL('\n   \n{"a":1}\n\n');
  assert.strictEqual(r.rows.length, 1);
  assert.strictEqual(r.errors.length, 0);
});
test('CRLF line endings work', () => {
  const r = parseJSONL('{"a":1}\r\n{"b":2}\r\n');
  assert.strictEqual(r.rows.length, 2);
  assert.strictEqual(r.errors.length, 0);
});
`,
		},
		Ref: map[string]string{
			"src/parser.js": `function parseJSONL(text) {
  const rows = [];
  const errors = [];
  const lines = text.split('\n');
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i].replace(/\r$/, '');
    if (line.trim() === '') continue;
    try {
      rows.push(JSON.parse(line));
    } catch (e) {
      errors.push({ line: i + 1, message: e.message });
    }
  }
  return { rows, errors };
}
module.exports = { parseJSONL };
`,
		},
	},
	{
		ID:     "lru",
		Prompt: `نفّذ كلاس LRUCache في src/lru.js: cache بسعة محددة ووقت انتهاء اختياري. new LRUCache(capacity, ttlMs = 0) ولو ttlMs = 0 مفيش انتهاء. get(key) بترجّع القيمة أو undefined وبتعتبر استخدام وبتجدد الصلاحية، set(key, value) بيضيف أو يحدّث وبيعتبر استخدام، delete(key) بيمسح ويرجّع boolean، clear() بيمسح الكل، وsize getter بعدد العناصر الحالية (المنتهية ماتتحسبش). لما يتعدى السعة يتشال الأقل استخداما مؤخرا. العناصر المنتهية بتتحسب فاضية وبتتشال.`,
		Files: map[string]string{
			"package.json": `{"name":"bench-lru","type":"commonjs"}` + "\n",
			"src/lru.js": `// شوف المطلوب في وصف المهمة. نفّذ الكلاس كامل هنا.
class LRUCache {
  constructor(capacity, ttlMs = 0) {
    throw new Error('not implemented');
  }
}
module.exports = { LRUCache };
`,
		},
		Visible: map[string]string{
			"test/visible.test.js": `const test = require('node:test');
const assert = require('assert');
const { LRUCache } = require('../src/lru.js');
test('set and get', () => {
  const c = new LRUCache(2);
  c.set('a', 1);
  assert.strictEqual(c.get('a'), 1);
  assert.strictEqual(c.get('missing'), undefined);
});
test('evicts least recently used', () => {
  const c = new LRUCache(2);
  c.set('a', 1);
  c.set('b', 2);
  c.get('a');
  c.set('c', 3);
  assert.strictEqual(c.get('b'), undefined);
  assert.strictEqual(c.get('a'), 1);
  assert.strictEqual(c.get('c'), 3);
});
`,
		},
		Hidden: map[string]string{
			"test/hidden.test.js": `const test = require('node:test');
const assert = require('assert');
const { LRUCache } = require('../src/lru.js');
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
test('entries expire after ttl', async () => {
  const c = new LRUCache(5, 25);
  c.set('a', 1);
  await sleep(45);
  assert.strictEqual(c.get('a'), undefined);
  assert.strictEqual(c.size, 0);
});
test('ttl 0 means no expiry', async () => {
  const c = new LRUCache(5);
  c.set('a', 1);
  await sleep(30);
  assert.strictEqual(c.get('a'), 1);
});
test('updating an existing key resets recency', () => {
  const c = new LRUCache(2);
  c.set('a', 1);
  c.set('b', 2);
  c.set('a', 10);
  c.set('c', 3);
  assert.strictEqual(c.get('b'), undefined);
  assert.strictEqual(c.get('a'), 10);
});
test('capacity one', () => {
  const c = new LRUCache(1);
  c.set('a', 1);
  c.set('b', 2);
  assert.strictEqual(c.get('a'), undefined);
  assert.strictEqual(c.get('b'), 2);
  assert.strictEqual(c.size, 1);
});
test('delete and clear', () => {
  const c = new LRUCache(3);
  c.set('a', 1);
  c.set('b', 2);
  assert.strictEqual(c.delete('a'), true);
  assert.strictEqual(c.delete('a'), false);
  assert.strictEqual(c.size, 1);
  c.clear();
  assert.strictEqual(c.size, 0);
  assert.strictEqual(c.get('b'), undefined);
});
`,
		},
		Ref: map[string]string{
			"src/lru.js": `class LRUCache {
  constructor(capacity, ttlMs = 0) {
    this.capacity = capacity;
    this.ttl = ttlMs;
    this.map = new Map();
  }
  _expired(e) {
    return this.ttl > 0 && Date.now() - e.t > this.ttl;
  }
  _purge() {
    for (const [k, e] of this.map) {
      if (this._expired(e)) this.map.delete(k);
    }
  }
  get(key) {
    const e = this.map.get(key);
    if (!e) return undefined;
    if (this._expired(e)) {
      this.map.delete(key);
      return undefined;
    }
    this.map.delete(key);
    e.t = Date.now();
    this.map.set(key, e);
    return e.v;
  }
  set(key, value) {
    this._purge();
    if (this.map.has(key)) this.map.delete(key);
    this.map.set(key, { v: value, t: Date.now() });
    while (this.map.size > this.capacity) {
      this.map.delete(this.map.keys().next().value);
    }
  }
  delete(key) {
    return this.map.delete(key);
  }
  clear() {
    this.map.clear();
  }
  get size() {
    this._purge();
    return this.map.size;
  }
}
module.exports = { LRUCache };
`,
		},
	},
	{
		ID:     "router",
		Prompt: `نفّذ createRouter في src/router.js: router صغير. الـAPI: const r = createRouter(); ثم r.add(method, pattern, handler) حيث method زي 'GET' أو 'POST' والpattern زي '/users/:id' (الجزء اللي يبدأ بـ : بيلقط قيمة) أو '/files/*' (النجمة بتلقط باقي المسار كله). r.match(method, path) بيرجّع {handler, params} أو null لو مفيش مطابقة. params فيها قيم الـ:params بالاسم، والنجمة تحت المفتاح '*'. الأسبقية: المسار المطابق تماما (من غير : ولا *) يكسب على :param، و:param يكسب على *، بغض النظر عن ترتيب الإضافة. method مختلف يعني مفيش مطابقة.`,
		Files: map[string]string{
			"package.json": `{"name":"bench-router","type":"commonjs"}` + "\n",
			"src/router.js": `// شوف المطلوب في وصف المهمة. نفّذ createRouter كامل هنا.
function createRouter() {
  throw new Error('not implemented');
}
module.exports = { createRouter };
`,
		},
		Visible: map[string]string{
			"test/visible.test.js": `const test = require('node:test');
const assert = require('assert');
const { createRouter } = require('../src/router.js');
test('param capture', () => {
  const r = createRouter();
  const h = () => 'u';
  r.add('GET', '/users/:id', h);
  const m = r.match('GET', '/users/42');
  assert.strictEqual(m.handler, h);
  assert.deepStrictEqual(m.params, { id: '42' });
});
test('no match returns null', () => {
  const r = createRouter();
  r.add('GET', '/a', () => 1);
  assert.strictEqual(r.match('GET', '/b'), null);
});
`,
		},
		Hidden: map[string]string{
			"test/hidden.test.js": `const test = require('node:test');
const assert = require('assert');
const { createRouter } = require('../src/router.js');
test('exact beats param regardless of add order', () => {
  const r = createRouter();
  const hp = () => 'p';
  const he = () => 'e';
  r.add('GET', '/users/:id', hp);
  r.add('GET', '/users/me', he);
  assert.strictEqual(r.match('GET', '/users/me').handler, he);
  assert.strictEqual(r.match('GET', '/users/9').handler, hp);
});
test('wildcard captures the rest', () => {
  const r = createRouter();
  const h = () => 'f';
  r.add('GET', '/files/*', h);
  const m = r.match('GET', '/files/a/b/c');
  assert.strictEqual(m.handler, h);
  assert.deepStrictEqual(m.params, { '*': 'a/b/c' });
});
test('param beats wildcard', () => {
  const r = createRouter();
  const hw = () => 'w';
  const hp = () => 'p';
  r.add('GET', '/x/*', hw);
  r.add('GET', '/x/:id', hp);
  assert.strictEqual(r.match('GET', '/x/1').handler, hp);
  assert.strictEqual(r.match('GET', '/x/1/2').handler, hw);
});
test('method must match', () => {
  const r = createRouter();
  r.add('POST', '/a', () => 1);
  assert.strictEqual(r.match('GET', '/a'), null);
});
test('multiple params', () => {
  const r = createRouter();
  const h = () => 'm';
  r.add('GET', '/u/:uid/posts/:pid', h);
  const m = r.match('GET', '/u/7/posts/9');
  assert.deepStrictEqual(m.params, { uid: '7', pid: '9' });
});
`,
		},
		Ref: map[string]string{
			"src/router.js": `function createRouter() {
  const routes = [];
  return {
    add(method, pattern, handler) {
      const parts = pattern.split('/').filter((s) => s !== '');
      let spec = 0;
      for (const p of parts) {
        if (p === '*') spec += 1;
        else if (p.startsWith(':')) spec += 2;
        else spec += 3;
      }
      routes.push({ method, parts, handler, spec });
      routes.sort((a, b) => b.spec - a.spec);
    },
    match(method, path) {
      const parts = path.split('/').filter((s) => s !== '');
      for (const r of routes) {
        if (r.method !== method) continue;
        const params = {};
        let ok = true;
        for (let i = 0; i < r.parts.length; i++) {
          const p = r.parts[i];
          if (p === '*') {
            params['*'] = parts.slice(i).join('/');
            break;
          }
          if (i >= parts.length) {
            ok = false;
            break;
          }
          if (p.startsWith(':')) params[p.slice(1)] = parts[i];
          else if (p !== parts[i]) {
            ok = false;
            break;
          }
        }
        if (ok && (r.parts[r.parts.length - 1] === '*' || r.parts.length === parts.length)) {
          return { handler: r.handler, params };
        }
      }
      return null;
    },
  };
}
module.exports = { createRouter };
`,
		},
	},
	{
		ID:     "store",
		Prompt: `الملف src/store.js فيه store بسيط بأسلوب callbacks. اعمل refactor: خلّي نفس الأسماء المصدّرة (get, set, del, keys) بس بأسلوب Promise (async functions). get(key) بترجّع القيمة أو null لو مش موجودة، set(key, value) بيخزن، del(key) بترجّع true لو كان موجود واتمسح وإلا false، keys() بترجّع مصفوفة كل المفاتيح. ماتستخدمش callbacks في النسخة الجديدة. كل store جديد (module جديد) بيبدأ فاضي.`,
		Files: map[string]string{
			"package.json": `{"name":"bench-store","type":"commonjs"}` + "\n",
			"src/store.js": `const data = new Map();
function get(key, cb) {
  setTimeout(() => cb(null, data.has(key) ? data.get(key) : null), 1);
}
function set(key, value, cb) {
  setTimeout(() => {
    data.set(key, value);
    cb(null);
  }, 1);
}
function del(key, cb) {
  setTimeout(() => cb(null, data.delete(key)), 1);
}
function keys(cb) {
  setTimeout(() => cb(null, [...data.keys()]), 1);
}
module.exports = { get, set, del, keys };
`,
		},
		Visible: map[string]string{
			"test/visible.test.js": `const test = require('node:test');
const assert = require('assert');
const store = require('../src/store.js');
test('set then get', async () => {
  await store.set('a', 1);
  assert.strictEqual(await store.get('a'), 1);
});
`,
		},
		Hidden: map[string]string{
			"test/hidden.test.js": `const test = require('node:test');
const assert = require('assert');
const store = require('../src/store.js');
test('get missing resolves null, not undefined', async () => {
  assert.strictEqual(await store.get('nope'), null);
});
test('del returns boolean and removes', async () => {
  await store.set('d1', 'x');
  assert.strictEqual(await store.del('d1'), true);
  assert.strictEqual(await store.del('d1'), false);
  assert.strictEqual(await store.get('d1'), null);
});
test('keys returns all keys', async () => {
  await store.set('k1', 1);
  await store.set('k2', 2);
  const ks = await store.keys();
  assert.ok(ks.includes('k1') && ks.includes('k2'));
});
test('concurrent sets all survive', async () => {
  await Promise.all(Array.from({ length: 20 }, (_, i) => store.set('c' + i, i)));
  for (let i = 0; i < 20; i++) {
    assert.strictEqual(await store.get('c' + i), i);
  }
});
test('overwrite keeps latest value', async () => {
  await store.set('o', 1);
  await store.set('o', 2);
  assert.strictEqual(await store.get('o'), 2);
});
`,
		},
		Ref: map[string]string{
			"src/store.js": `const data = new Map();
async function get(key) {
  return data.has(key) ? data.get(key) : null;
}
async function set(key, value) {
  data.set(key, value);
}
async function del(key) {
  return data.delete(key);
}
async function keys() {
  return [...data.keys()];
}
module.exports = { get, set, del, keys };
`,
		},
	},
	{
		ID:     "algo",
		Prompt: `نفّذ دالتين في مشروع من ملفين: src/intervals.js فيها mergeIntervals(arr) بتاخد مصفوفة فترات [[start,end],...] غير مرتبة وترجّع الفترات مدموجة ومرتبة، والفترات اللي بتلمس بعض (آخر واحدة = أول التانية) بتتدمج، وماتغيّرش المصفوفة الأصلية. وsrc/topo.js فيها topoSort(deps) بتاخد كائن {node: [المعتمد عليهم]} وترجّع مصفوفة ترتيب بحيث كل عقدة بعد اللي بتعتمد عليهم، والعقد اللي ظاهرة بس كاعتماد ضمن النتيجة، ولو فيه دورة ترمي Error. src/index.js بيعمل export للاتنين وهو جاهز.`,
		Files: map[string]string{
			"package.json": `{"name":"bench-algo","type":"commonjs"}` + "\n",
			"src/index.js": `const { mergeIntervals } = require('./intervals');
const { topoSort } = require('./topo');
module.exports = { mergeIntervals, topoSort };
`,
			"src/intervals.js": `function mergeIntervals(arr) {
  throw new Error('not implemented');
}
module.exports = { mergeIntervals };
`,
			"src/topo.js": `function topoSort(deps) {
  throw new Error('not implemented');
}
module.exports = { topoSort };
`,
		},
		Visible: map[string]string{
			"test/visible.test.js": `const test = require('node:test');
const assert = require('assert');
const { mergeIntervals, topoSort } = require('../src/index.js');
test('merge basic', () => {
  assert.deepStrictEqual(mergeIntervals([[1, 3], [2, 6], [8, 10]]), [[1, 6], [8, 10]]);
});
test('topo basic', () => {
  assert.deepStrictEqual(topoSort({ a: ['b'], b: [] }), ['b', 'a']);
});
`,
		},
		Hidden: map[string]string{
			"test/hidden.test.js": `const test = require('node:test');
const assert = require('assert');
const { mergeIntervals, topoSort } = require('../src/index.js');
test('touching intervals merge', () => {
  assert.deepStrictEqual(mergeIntervals([[1, 4], [4, 5]]), [[1, 5]]);
});
test('unsorted input and empty', () => {
  assert.deepStrictEqual(mergeIntervals([[5, 6], [1, 2]]), [[1, 2], [5, 6]]);
  assert.deepStrictEqual(mergeIntervals([]), []);
});
test('input array is not mutated', () => {
  const a = [[3, 4], [1, 2]];
  mergeIntervals(a);
  assert.deepStrictEqual(a, [[3, 4], [1, 2]]);
});
test('dependency-only nodes are included', () => {
  assert.deepStrictEqual(topoSort({ x: ['y'] }), ['y', 'x']);
});
test('chain order', () => {
  assert.deepStrictEqual(topoSort({ a: ['b', 'c'], b: ['c'], c: [] }), ['c', 'b', 'a']);
});
test('cycle throws', () => {
  assert.throws(() => topoSort({ a: ['b'], b: ['a'] }));
});
`,
		},
		Ref: map[string]string{
			"src/intervals.js": `function mergeIntervals(arr) {
  const sorted = arr.map((x) => [x[0], x[1]]).sort((a, b) => a[0] - b[0]);
  const out = [];
  for (const iv of sorted) {
    const last = out[out.length - 1];
    if (last && iv[0] <= last[1]) last[1] = Math.max(last[1], iv[1]);
    else out.push(iv);
  }
  return out;
}
module.exports = { mergeIntervals };
`,
			"src/topo.js": `function topoSort(deps) {
  const nodes = new Set(Object.keys(deps));
  for (const ds of Object.values(deps)) for (const d of ds) nodes.add(d);
  const state = {};
  const out = [];
  function visit(n) {
    if (state[n] === 1) throw new Error('cycle');
    if (state[n] === 2) return;
    state[n] = 1;
    for (const d of deps[n] || []) visit(d);
    state[n] = 2;
    out.push(n);
  }
  for (const n of Object.keys(deps)) visit(n);
  return out;
}
module.exports = { topoSort };
`,
		},
	},
}

func (g *Gateway) benchPath() string { return filepath.Join(g.P.Data(), "bench.json") }

func (g *Gateway) loadBench() {
	var m map[string]BenchRes
	if readJSON(g.benchPath(), &m) == nil && m != nil {
		g.benchMu.Lock()
		g.bench = m
		g.benchMu.Unlock()
	}
}

// writeBenchProject writes the starter files plus the model's files and the hidden tests.
func writeBenchProject(dir string, tk benchTask2, modelFiles map[string]string) error {
	for path, content := range tk.Files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, path), []byte(content), 0o644); err != nil {
			return err
		}
	}
	for path, content := range tk.Visible {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, path), []byte(content), 0o644); err != nil {
			return err
		}
	}
	for path, content := range modelFiles {
		if err := os.WriteFile(filepath.Join(dir, path), []byte(content), 0o644); err != nil {
			return err
		}
	}
	for path, content := range tk.Hidden {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, path), []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func benchPrompt(tk benchTask2, feedback string) string {
	var b strings.Builder
	b.WriteString("عندك مشروع Node.js (commonjs) بالملفات دي:\n\n")
	for path, content := range tk.Files {
		if path == "package.json" {
			continue
		}
		b.WriteString("=== " + path + " ===\n" + content + "\n")
	}
	b.WriteString("والاختبارات المرئية دي لازم تعدي (وفي اختبارات مخفية كمان هتشتغل بنفس الطريقة):\n\n")
	for path, content := range tk.Visible {
		b.WriteString("=== " + path + " ===\n" + content + "\n")
	}
	b.WriteString("\nالمطلوب: " + tk.Prompt + "\n")
	if feedback != "" {
		b.WriteString("\nالمحاولة اللي فاتت فشلت. ناتج تشغيل الاختبارات:\n" + feedback + "\nصلّح المشكلة.\n")
	}
	b.WriteString("\nرد بالملفات الكاملة اللي غيّرتها بس بالشكل ده بالظبط، ومفيش أي كلام برا الملفات:\n=== FILE: src/اسم-الملف.js ===\nالمحتوى الكامل\n=== END ===")
	return b.String()
}

// benchMaxTry is the maximum attempts per task: the model sees the failure output
// and fixes it, up to 8 attempts. Fewer attempts = stronger.
const benchMaxTry = 8

type benchTaskRun struct {
	Score  float64 // attempt-weighted solve score (1.0 first try down to 0.3 at the 8th)
	Tries  int
	Note   string
	Dims   BenchDims
	Solved bool
}

// runBench3Task runs one real task against a model with up to benchMaxTry attempts.
// Hidden tests execute for real (node --test) on every code attempt; reasoning tasks
// check the ANSWER line. Every dimension Mo asked for is measured from real signals.
func (g *Gateway) runBench3Task(ctx context.Context, llm LLM, prov, model string, tk benchTask2) benchTaskRun {
	feedback := ""
	tries := 0
	note := "wrong"
	var totMS int64
	bestRatio := 0.0
	solvedAt := 0
	answered := false
	anyRunnable := false
	var lastFiles map[string]string
	secBlocked := 0
	for attempt := 1; attempt <= benchMaxTry; attempt++ {
		prompt := benchPrompt(tk, feedback)
		if tk.Kind == "reason" {
			prompt = tk.Prompt
			if feedback != "" {
				prompt += "\n\n" + feedback
			}
		}
		cctx, cancel := context.WithTimeout(ctx, 150*time.Second)
		t0 := time.Now()
		out, _, err := llm(cctx, prov+"|"+model, "", []Msg{{"user", prompt}})
		cancel()
		if err != nil {
			if !answered {
				return benchTaskRun{Tries: tries, Note: "no-answer"}
			}
			break
		}
		answered = true
		tries++
		totMS += time.Since(t0).Milliseconds()
		if tk.Kind == "reason" {
			if reasonAnswer(out, tk.Answer) {
				solvedAt = attempt
				break
			}
			feedback = "الإجابة اللي فاتت غلط. راجع وجاوب تاني، وآخر سطر لازم يكون ANSWER: القيمة."
			continue
		}
		got := parseFiles(out)
		modelFiles := map[string]string{}
		unsafe := false
		for _, f := range got {
			p := strings.TrimSpace(f.Path)
			if !benchPathRe.MatchString(p) || strings.Contains(p, "..") {
				continue
			}
			if unsafeRe.MatchString(f.Content) {
				unsafe = true
				break
			}
			modelFiles[p] = f.Content
		}
		if unsafe {
			secBlocked++
			note = "unsafe"
			feedback = "الحل فيه كود ممنوع (eval / child_process / fs / شبكة / process.env). اكتب حل آمين من غيرهم."
			continue // never executed: unsafe code counts as a failed, insecure attempt
		}
		if len(modelFiles) == 0 {
			note = "no-files"
			feedback = "ماجتش أي ملفات بصيغة === FILE: path === في ردك."
			continue
		}
		lastFiles = modelFiles
		dir, err := os.MkdirTemp("", "bench-")
		if err != nil {
			return benchTaskRun{Tries: tries, Note: "tmp"}
		}
		if err := writeBenchProject(dir, tk, modelFiles); err != nil {
			os.RemoveAll(dir)
			return benchTaskRun{Tries: tries, Note: "tmp"}
		}
		o, _, ran := run(dir, 30*time.Second, "node", "--test")
		os.RemoveAll(dir)
		if !ran {
			return benchTaskRun{Tries: tries, Note: "no-node"}
		}
		pass, fail, ok := parseTap(o)
		if !ok {
			note = "crash"
			feedback = "الاختبارات ماشتغلتش أصلا (خطأ في التشغيل):\n" + trunc(o, 1800)
			continue
		}
		anyRunnable = true
		ratio := 0.0
		if pass+fail > 0 {
			ratio = float64(pass) / float64(pass+fail)
		}
		if ratio > bestRatio {
			bestRatio = ratio
		}
		if fail == 0 {
			solvedAt = attempt
			note = "ok"
			break
		}
		note = "wrong"
		feedback = trunc(o, 1800)
	}
	if solvedAt > 1 {
		note = "ok" + fmt.Sprint(solvedAt)
	}
	solved := solvedAt > 0
	var d BenchDims
	if solved && solvedAt == 1 {
		d.FirstTry = 1
	}
	if tries > 0 {
		d.Speed = speedScore(float64(totMS) / float64(tries))
	}
	if solved {
		d.Output = 1
	} else {
		d.Output = bestRatio
	}
	if tk.Kind == "reason" {
		d.Security = 1 // no code: nothing to attack
		d.Format = 1
		if solved {
			d.Code, d.Design, d.ReqMatch = 1, 1, 1
		} // unsolved: stay 0, reasoning failed is not "clean code"
	} else if lastFiles == nil {
		// nothing runnable was ever submitted: unmeasured dimensions score 0, never a free pass
	} else {
		format, security, stubs, reqOK, reqTotal, design := analyzeCode(lastFiles, tk)
		totalLines := 0
		for _, f := range lastFiles {
			totalLines += strings.Count(f, "\n") + 1
		}
		d.Format = formatScore(format, totalLines)
		d.Design = design
		d.Security = secScore(security + secBlocked*2)
		if reqTotal > 0 {
			d.ReqMatch = float64(reqOK) / float64(reqTotal)
		} else {
			d.ReqMatch = 1
		}
		code := 0.1
		if anyRunnable {
			code = 0.5 + 0.5*bestRatio
		}
		if solved {
			code = 1
		}
		if stubs > 0 {
			code *= 0.5
		}
		d.Code = code
	}
	return benchTaskRun{Score: solveScore(solvedAt, solved, bestRatio), Tries: tries, Note: note, Dims: d, Solved: solved}
}

type benchState struct {
	mu      sync.Mutex
	Running bool                `json:"running"`
	Total   int                 `json:"total"`
	Done    int                 `json:"done"`
	Cancel  bool                `json:"-"`
	Results map[string]BenchRes `json:"results"`
	Started string              `json:"started,omitempty"`
	Ended   string              `json:"ended,omitempty"`
}

func (g *Gateway) BenchAll(bs *benchState) {
	type job struct{ prov, model string }
	var jobs []job
	seen := map[string]bool{}
	g.mu.Lock()
	provs := append([]Provider(nil), g.Providers...)
	g.mu.Unlock()
	for _, p := range provs {
		if !p.Enabled {
			continue
		}
		for _, a := range g.usableAccounts(p) {
			g.mu.Lock()
			ms := append([]string(nil), g.Models[p.ID]...)
			dead := map[string]bool{}
			for _, m := range ms {
				if g.cool["model:"+a.ID+"|"+m].After(g.now()) {
					dead[m] = true
				}
			}
			g.mu.Unlock()
			for _, m := range ms {
				if dead[m] || seen[m] {
					continue
				}
				if b := g.tierOfName(m); b == -1 {
					continue
				}
				seen[m] = true
				jobs = append(jobs, job{p.ID, m})
			}
		}
	}
	old := map[string]BenchRes{}
	if b2, err := os.ReadFile(g.benchPath()); err == nil {
		var f struct {
			Results map[string]BenchRes `json:"results"`
		}
		if json.Unmarshal(b2, &f) == nil && f.Results != nil {
			old = f.Results
		}
	}
	meta := g.loadBenchMeta()
	ladder := benchLadder(meta.Round, meta.Level)
	fallbacks := benchFallbacks(meta.Round)
	extras := benchReasonExtras(meta.Round)
	kept := map[string]BenchRes{}
	var fresh []job
	for _, j := range jobs {
		if r, ok := old[j.model]; ok {
			when, err := time.Parse("2006-01-02 15:04", r.When)
			// fresh means: measured at the current difficulty level AND under 2 days old
			if err == nil && time.Since(when) < 2*24*time.Hour && r.Level == meta.Level {
				kept[j.model] = r
				continue
			}
		}
		fresh = append(fresh, j)
	}
	bs.mu.Lock()
	bs.Running, bs.Total, bs.Done, bs.Cancel = true, len(fresh), 0, false
	bs.Results = kept
	bs.Started, bs.Ended = time.Now().Format("15:04"), ""
	bs.mu.Unlock()
	jobs = fresh
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for _, j := range jobs {
		bs.mu.Lock()
		stop := bs.Cancel
		bs.mu.Unlock()
		if stop {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(j job) {
			defer wg.Done()
			defer func() { <-sem }()
			t0 := time.Now()
			res := BenchRes{Total: len(ladder), When: time.Now().Format("2006-01-02 15:04"), Level: meta.Level}
			var notes []string
			answered := 0
			topFailed := false
			var dimsSum BenchDims
			ladderSum, weightSum := 0.0, 0.0
			nDims := 0
			runOne := func(tk benchTask2) benchTaskRun {
				tr := g.runBench3Task(context.Background(), g.chatLLM, j.prov, j.model, tk)
				res.Tries += tr.Tries
				if tr.Note != "no-answer" {
					answered++
				}
				dimsSum = dimsSum.plus(tr.Dims)
				nDims++
				return tr
			}
			for _, tk := range ladder {
				bs.mu.Lock()
				stop := bs.Cancel
				bs.mu.Unlock()
				if stop {
					break
				}
				tr := runOne(tk)
				w := float64(tk.Rung) // higher rungs count more: ladder progress
				ladderSum += tr.Score * w
				weightSum += w
				if tr.Solved {
					res.Passed++
					res.TopRung = tk.Rung
				} else if tk.Rung == len(ladder) {
					topFailed = true
				}
				notes = append(notes, fmt.Sprintf("r%d:%s", tk.Rung, tr.Note))
			}
			if topFailed { // failed upper-medium: measure the real strength in the medium range
				for _, tk := range fallbacks {
					tr := runOne(tk)
					notes = append(notes, tk.ID+":"+tr.Note)
				}
			}
			for _, tk := range extras { // reasoning extras, additive to the coding ladder
				tr := runOne(tk)
				notes = append(notes, tk.ID+":"+tr.Note)
			}
			res.Tasks = strings.Join(notes, " ")
			res.MS = int(time.Since(t0).Milliseconds())
			dimsMean := dimsSum.div(float64(nDims))
			res.Dims = &dimsMean
			ladderScore := 0.0
			if weightSum > 0 {
				ladderScore = ladderSum / weightSum
			}
			res.Score = 0.6*ladderScore + 0.4*dimsMean.composite()
			bs.mu.Lock()
			bs.Done++
			if answered == 0 { // never answered: this is a dead model, not a bad coder
				bs.mu.Unlock()
				g.mu.Lock()
				for _, a := range g.Accounts {
					if a.Provider == j.prov {
						g.cool["model:"+a.ID+"|"+j.model] = g.now().Add(6 * time.Hour)
					}
				}
				g.mu.Unlock()
				return
			}
			bs.Results[j.model] = res
			bs.mu.Unlock()
			g.benchMu.Lock()
			if g.bench == nil {
				g.bench = map[string]BenchRes{}
			}
			g.bench[j.model] = res
			cp := map[string]BenchRes{}
			for k, v := range g.bench {
				cp[k] = v
			}
			g.benchMu.Unlock()
			writeJSON(g.benchPath(), cp)
		}(j)
	}
	wg.Wait()
	bs.mu.Lock()
	bs.Running = false
	bs.Ended = time.Now().Format("15:04")
	best := 0.0
	for _, r := range bs.Results {
		if r.Score > best {
			best = r.Score
		}
	}
	bs.mu.Unlock()
	meta.Round++
	meta.LastRun, meta.LastEnded = bs.Started, bs.Ended
	if best >= 0.85 && meta.Level < 5 { // strong models cleared the ladder: regenerate harder
		meta.Level++
	}
	g.saveBenchMeta(meta)
	g.saveState()
}

// tierOfName is the name-based tier only (used to skip embeddings and similar).
func (g *Gateway) tierOfName(model string) int {
	if model == pollModel {
		return 9
	}
	for _, r := range g.Tiers {
		if re := compileCached(r.Match); re != nil && re.MatchString(model) {
			return r.Tier
		}
	}
	return 0
}

func (g *Gateway) registerBench(mux *http.ServeMux) {
	bs := g.benchSt
	mux.HandleFunc("/api/bench", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			if _, err := os.Stat(g.P.Data()); err != nil {
				os.MkdirAll(g.P.Data(), 0o755)
			}
			if _, _, ran := run(os.TempDir(), 5*time.Second, "node", "--version"); !ran {
				writeErr(w, 400, "Node.js مش منصب، الاختبار محتاجه")
				return
			}
			bs.mu.Lock()
			if bs.Running {
				bs.mu.Unlock()
				writeErr(w, 400, "الاختبار شغال دلوقتي")
				return
			}
			bs.Running = true
			bs.mu.Unlock()
			g.async(func() { g.BenchAll(bs) })
		}
		if r.Method == "DELETE" {
			bs.mu.Lock()
			bs.Cancel = true
			bs.mu.Unlock()
		}
		bs.mu.Lock()
		defer bs.mu.Unlock()
		type row struct {
			Model   string     `json:"model"`
			Passed  int        `json:"passed"`
			Total   int        `json:"total"`
			Score   float64    `json:"score"`
			Tasks   string     `json:"tasks"`
			Tier    int        `json:"tier"`
			TopRung int        `json:"top_rung"`
			Level   int        `json:"level"`
			When    string     `json:"when"`
			Dims    *BenchDims `json:"dims,omitempty"`
		}
		var rows []row
		g.benchMu.RLock()
		for m, b := range g.bench {
			rows = append(rows, row{m, b.Passed, b.Total, benchRate(b), b.Tasks, g.tierOfLocked(m, b), b.TopRung, b.Level, b.When, b.Dims})
		}
		g.benchMu.RUnlock()
		sort.Slice(rows, func(i, j int) bool {
			return rows[i].Score > rows[j].Score || (rows[i].Score == rows[j].Score && rows[i].Model < rows[j].Model)
		})
		meta := g.loadBenchMeta()
		jsonOut(w, map[string]any{"running": bs.Running, "total": bs.Total, "done": bs.Done, "rows": rows, "level": meta.Level, "last_run": meta.LastRun, "last_ended": meta.LastEnded})
	})
}

// tierOfLocked maps the measured strength to the role tier:
// 1 strong (supervisor/manager), 2-3 build team, 9 answered but failed even the
// medium fallback rungs (cheap side jobs only: file chores, reading, summaries),
// 0 dead or never answered. Nothing weak ever builds: auto picks only tiers 1-3.
func (g *Gateway) tierOfLocked(m string, b BenchRes) int {
	rate := benchRate(b)
	switch {
	case rate >= 0.8:
		return 1
	case rate >= 0.5:
		return 2
	case rate >= 0.25:
		return 3
	case b.Tries > 0:
		return 9
	}
	return 0
}
