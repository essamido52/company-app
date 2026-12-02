package app

// Benchmark ladder generator: every round builds a NEW ladder of 10 graded coding
// rungs from a seed, hardest rung = upper-medium (not trivial, not extreme), plus 2
// fallback rungs (one medium, one just below medium) for models that fail the top,
// plus 2 reasoning extras. Correct answers come from the Go reference implementations
// below, never from a model. Same (round, rung) always yields the same task, so
// regression tests and reruns are deterministic.

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// benchMeta tracks the difficulty level and round counter across runs.
type benchMeta struct {
	Level     int    `json:"level"` // current difficulty level, starts at 1
	Round     int    `json:"round"` // rounds run so far, seeds the generator
	LastRun   string `json:"last_run"`
	LastEnded string `json:"last_ended"`
}

func (g *Gateway) benchMetaPath() string { return filepath.Join(g.P.Data(), "bench-meta.json") }

func (g *Gateway) loadBenchMeta() benchMeta {
	m := benchMeta{Level: 1}
	readJSON(g.benchMetaPath(), &m)
	if m.Level < 1 {
		m.Level = 1
	}
	return m
}

func (g *Gateway) saveBenchMeta(m benchMeta) {
	os.MkdirAll(g.P.Data(), 0o755)
	writeJSON(g.benchMetaPath(), m)
}

// rungLabel names the explicit difficulty level shown in the UI.
func rungLabel(rung int) string {
	switch {
	case rung <= 2:
		return "منخفض"
	case rung <= 4:
		return "منخفض-عالي"
	case rung <= 6:
		return "متوسط"
	case rung <= 8:
		return "متوسط مرتفع"
	default:
		return "متوسط-عالي"
	}
}

// benchLadder builds the 10 coding rungs for a round, hardest last (upper-medium).
// The difficulty level shifts the whole ladder up as strong models clear rounds,
// capped at 10 so the ceiling stays upper-medium, never extreme.
func benchLadder(round, level int) []benchTask2 {
	fams := []func(*rand.Rand, int) benchTask2{genOrder, genKPath, genExpr, genWIS}
	var out []benchTask2
	for rung := 1; rung <= 10; rung++ {
		d := rung + 2*(level-1)
		if d > 10 {
			d = 10
		}
		rnd := rand.New(rand.NewSource(int64(round*7919 + rung*104729 + level*13)))
		tk := fams[(rung-1)%len(fams)](rnd, d)
		tk.Rung = rung
		tk.LevelName = rungLabel(rung)
		tk.ID = fmt.Sprintf("%s-r%d", tk.ID, rung)
		out = append(out, tk)
	}
	return out
}

// benchFallbacks builds the 2 extra rungs used when a model fails the top of the
// ladder: one medium, one just below medium, so weak models still get a real
// measurement in their range.
func benchFallbacks(round int) []benchTask2 {
	mk := func(i int) *rand.Rand { return rand.New(rand.NewSource(int64(round*6553 + i*7867 + 17))) }
	med := genExpr(mk(1), 5)
	med.ID, med.Rung, med.LevelName = "fallback-med", -5, "متوسط (احتياطي)"
	low := genKPath(mk(2), 3)
	low.ID, low.Rung, low.LevelName = "fallback-low", -3, "منخفض-عالي (احتياطي)"
	return []benchTask2{med, low}
}

// benchReasonExtras builds the 2 reasoning tasks (no code; the answer text is checked).
func benchReasonExtras(round int) []benchTask2 {
	mk := func(i int) *rand.Rand { return rand.New(rand.NewSource(int64(round*4241 + i*5381 + 31))) }
	a := genReason(mk(1), 3)
	b := genReasonMath(mk(2), 3)
	return []benchTask2{a, b}
}

// ------------------------------------------------ 1) weighted interval scheduling

type wisIV struct{ s, e, w int }

func wisSolve(iv []wisIV) int {
	ev := append([]wisIV(nil), iv...)
	sort.Slice(ev, func(i, j int) bool { return ev[i].e < ev[j].e })
	ends := make([]int, len(ev))
	for i, x := range ev {
		ends[i] = x.e
	}
	dp := make([]int, len(ev)+1)
	for i := 1; i <= len(ev); i++ {
		p := sort.Search(i-1, func(j int) bool { return ends[j] > ev[i-1].s })
		take := dp[p] + ev[i-1].w
		if take > dp[i-1] {
			dp[i] = take
		} else {
			dp[i] = dp[i-1]
		}
	}
	return dp[len(ev)]
}

func jsIVs(iv []wisIV) string {
	parts := make([]string, len(iv))
	for i, x := range iv {
		parts[i] = fmt.Sprintf("[%d,%d,%d]", x.s, x.e, x.w)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

const wisRefJS = `function maxWeightedInterval(intervals) {
  const ev = intervals.slice().sort((a, b) => a[1] - b[1]);
  const n = ev.length;
  const dp = new Array(n + 1).fill(0);
  for (let i = 0; i < n; i++) {
    let lo = -1, hi = i - 1;
    while (lo < hi) { const mid = (lo + hi + 1) >> 1; if (ev[mid][1] <= ev[i][0]) lo = mid; else hi = mid - 1; }
    const take = (lo >= 0 ? dp[lo + 1] : 0) + ev[i][2];
    dp[i + 1] = take > dp[i] ? take : dp[i];
  }
  return dp[n];
}
module.exports = { maxWeightedInterval };
`

func genWIS(rnd *rand.Rand, d int) benchTask2 {
	n := 4 + d*2
	maxSpan := 5 + d
	mk := func() []wisIV {
		iv := make([]wisIV, n)
		for i := range iv {
			s := rnd.Intn(40)
			iv[i] = wisIV{s, s + 1 + rnd.Intn(maxSpan), 1 + rnd.Intn(20)}
		}
		return iv
	}
	small := []wisIV{{0, 3, 5}, {1, 4, 6}, {3, 6, 5}, {4, 7, 4}}
	ncase := 2 + d/4
	var hid strings.Builder
	hid.WriteString("const test = require('node:test');\nconst assert = require('node:assert');\nconst { maxWeightedInterval } = require('../src/sched.js');\n")
	for i := 0; i < ncase; i++ {
		c := mk()
		hid.WriteString(fmt.Sprintf("test('hidden %d', () => {\n  assert.strictEqual(maxWeightedInterval(%s), %d);\n});\n", i+1, jsIVs(c), wisSolve(c)))
	}
	return benchTask2{
		ID:     "wis",
		Prompt: `اكتب في src/sched.js function اسمها maxWeightedInterval(intervals). كل عنصر في intervals مصفوفة [start, end, weight]. المطلوب أكبر مجموع weights لفترات مش متداخلة (فترة بتنتهي عند end تقدر تتبعها فترة بتبدأ عند end بالظبط). لازم حل فعّال (مش brute force): المدخلات ممكن توصل 60 فترة. صدّر الدالة بـ module.exports.`,
		Files: map[string]string{
			"package.json": `{"name":"bench-wis","type":"commonjs"}` + "\n",
			"src/sched.js": `// maxWeightedInterval(intervals): كل عنصر [start, end, weight]
// بترجع أكبر مجموع weights لفترات مش متداخلة
function maxWeightedInterval(intervals) {
  // اكتب الحل هنا
}
module.exports = { maxWeightedInterval };
`,
		},
		Visible: map[string]string{
			"test/visible.test.js": "const test = require('node:test');\nconst assert = require('node:assert');\nconst { maxWeightedInterval } = require('../src/sched.js');\ntest('small', () => {\n  assert.strictEqual(maxWeightedInterval(" + jsIVs(small) + "), " + strconv.Itoa(wisSolve(small)) + ");\n});\n",
		},
		Hidden:    map[string]string{"test/hidden.test.js": hid.String()},
		Ref:       map[string]string{"src/sched.js": wisRefJS},
		ReqFiles:  []string{"src/sched.js"},
		ReqExport: []string{"maxWeightedInterval"},
	}
}

// ------------------------------------------------ 2) arithmetic expression parser

// exprParseGo is the Go reference parser with exactly the documented precedence:
// ^ highest and right-associative, then unary minus, then * and %, then + and -.
func exprParseGo(s string) int {
	i := 0
	skip := func() {
		for i < len(s) && s[i] == ' ' {
			i++
		}
	}
	var parseAdd, parseMul, parseUnary, parsePow, parseAtom func() int
	parseAdd = func() int {
		v := parseMul()
		for {
			skip()
			if i < len(s) && s[i] == '+' {
				i++
				v += parseMul()
			} else if i < len(s) && s[i] == '-' {
				i++
				v -= parseMul()
			} else {
				return v
			}
		}
	}
	parseMul = func() int {
		v := parseUnary()
		for {
			skip()
			if i < len(s) && s[i] == '*' {
				i++
				v *= parseUnary()
			} else if i < len(s) && s[i] == '%' {
				i++
				v %= parseUnary()
			} else {
				return v
			}
		}
	}
	parseUnary = func() int {
		skip()
		if i < len(s) && s[i] == '-' {
			i++
			return -parseUnary()
		}
		return parsePow()
	}
	parsePow = func() int {
		b := parseAtom()
		skip()
		if i < len(s) && s[i] == '^' {
			i++
			e := parseUnary()
			r := 1
			for k := 0; k < e; k++ {
				r *= b
			}
			return r
		}
		return b
	}
	parseAtom = func() int {
		skip()
		if i < len(s) && s[i] == '(' {
			i++
			v := parseAdd()
			skip()
			if i < len(s) && s[i] == ')' {
				i++
			}
			return v
		}
		n := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			n = n*10 + int(s[i]-'0')
			i++
		}
		return n
	}
	return parseAdd()
}

type exprNode struct {
	op   byte // '+','-','*','%','^','u' (unary minus), 0 = number
	num  int
	l, r *exprNode
}

func exprEval(n *exprNode) int {
	switch n.op {
	case 0:
		return n.num
	case 'u':
		return -exprEval(n.l)
	case '+':
		return exprEval(n.l) + exprEval(n.r)
	case '-':
		return exprEval(n.l) - exprEval(n.r)
	case '*':
		return exprEval(n.l) * exprEval(n.r)
	case '%':
		d := exprEval(n.r)
		if d == 0 {
			return 0
		}
		return exprEval(n.l) % d
	case '^':
		b, e := exprEval(n.l), exprEval(n.r)
		if e < 0 {
			return 0
		}
		r := 1
		for i := 0; i < e; i++ {
			r *= b
		}
		return r
	}
	return 0
}

// exprRender prints the tree FULLY parenthesized: any correct parser must agree with it.
func exprRender(n *exprNode) string {
	switch n.op {
	case 0:
		return strconv.Itoa(n.num)
	case 'u':
		return "(-" + exprRender(n.l) + ")"
	default:
		return "(" + exprRender(n.l) + string(n.op) + exprRender(n.r) + ")"
	}
}

func genExprTree(rnd *rand.Rand, depth int) *exprNode {
	if depth <= 0 {
		return &exprNode{num: 1 + rnd.Intn(9)}
	}
	switch rnd.Intn(6) {
	case 0:
		return &exprNode{op: 'u', l: genExprTree(rnd, depth-1)}
	case 1:
		r := &exprNode{num: 1 + rnd.Intn(3)}
		return &exprNode{op: '^', l: genExprTree(rnd, depth-1), r: r}
	case 2:
		return &exprNode{op: '%', l: genExprTree(rnd, depth-1), r: &exprNode{num: 2 + rnd.Intn(7)}}
	default:
		ops := []byte{'+', '-', '*'}
		return &exprNode{op: ops[rnd.Intn(3)], l: genExprTree(rnd, depth-1), r: genExprTree(rnd, depth-1)}
	}
}

// genFlatExpr makes an unparenthesized sequence n op n op n with ops in {+,-,*},
// expected computed by the Go reference parser (precedence matters, no % to avoid
// division by zero on intermediate values).
func genFlatExpr(rnd *rand.Rand, terms int) (string, int) {
	var b strings.Builder
	b.WriteString(strconv.Itoa(1 + rnd.Intn(9)))
	for i := 1; i < terms; i++ {
		op := []byte{'+', '-', '*'}[rnd.Intn(3)]
		b.WriteByte(op)
		b.WriteString(strconv.Itoa(1 + rnd.Intn(9)))
	}
	s := b.String()
	return s, exprParseGo(s)
}

const exprRefJS = `function evalExpr(s) {
  let i = 0;
  const skip = () => { while (i < s.length && s[i] === ' ') i++; };
  function parseAdd() {
    let v = parseMul();
    for (;;) {
      skip();
      if (s[i] === '+') { i++; v = v + parseMul(); }
      else if (s[i] === '-') { i++; v = v - parseMul(); }
      else return v;
    }
  }
  function parseMul() {
    let v = parseUnary();
    for (;;) {
      skip();
      if (s[i] === '*') { i++; v = v * parseUnary(); }
      else if (s[i] === '%') { i++; v = v % parseUnary(); }
      else return v;
    }
  }
  function parseUnary() {
    skip();
    if (s[i] === '-') { i++; return -parseUnary(); }
    return parsePow();
  }
  function parsePow() {
    const b = parseAtom();
    skip();
    if (s[i] === '^') {
      i++;
      const e = parseUnary();
      let r = 1;
      for (let k = 0; k < e; k++) r *= b;
      return r;
    }
    return b;
  }
  function parseAtom() {
    skip();
    if (s[i] === '(') {
      i++;
      const v = parseAdd();
      skip();
      if (s[i] === ')') i++;
      return v;
    }
    let n = 0;
    while (i < s.length && s[i] >= '0' && s[i] <= '9') { n = n * 10 + (s[i] - '0'); i++; }
    return n;
  }
  return parseAdd();
}
module.exports = { evalExpr };
`

func genExpr(rnd *rand.Rand, d int) benchTask2 {
	depth := 1 + (d+1)/2
	mkTree := func() (string, int) {
		for tries := 0; tries < 40; tries++ {
			t := genExprTree(rnd, depth)
			v := exprEval(t)
			if v > -1e12 && v < 1e12 {
				return exprRender(t), v
			}
		}
		return "2+2", 4
	}
	vs, vv := mkTree()
	fs, fv := genFlatExpr(rnd, 3+d/2)
	var visT strings.Builder
	visT.WriteString("const test = require('node:test');\nconst assert = require('node:assert');\nconst { evalExpr } = require('../src/expr.js');\n")
	visT.WriteString(fmt.Sprintf("test('visible 1', () => { assert.strictEqual(evalExpr(%s), %d); });\n", strconv.Quote(vs), vv))
	visT.WriteString(fmt.Sprintf("test('visible 2', () => { assert.strictEqual(evalExpr(%s), %d); });\n", strconv.Quote(fs), fv))
	nhid := 3 + d/3
	var hid strings.Builder
	hid.WriteString("const test = require('node:test');\nconst assert = require('node:assert');\nconst { evalExpr } = require('../src/expr.js');\n")
	for i := 0; i < nhid; i++ {
		var s string
		var v int
		if i%2 == 0 {
			s, v = mkTree()
		} else {
			s, v = genFlatExpr(rnd, 3+d/2)
		}
		hid.WriteString(fmt.Sprintf("test('hidden %d', () => {\n  assert.strictEqual(evalExpr(%s), %d);\n});\n", i+1, strconv.Quote(s), v))
	}
	return benchTask2{
		ID:     "expr",
		Prompt: `اكتب في src/expr.js function اسمها evalExpr(s) بتحسب قيمة تعبير حسابي (string) فيه أرقام صحيحة والعمليات + - * % والأس ^ وأقواس والسالب الأحادي زي (-3). الأولويات: ^ الأعلى وهي right-associative، بعدها السالب الأحادي، بعدها * و %، وبعدها + و -. القسمة / مش مطلوبة. كل النتايج أرقام صحيحة. ممنوع eval أو new Function نهائيا: اكتب parser حقيقي. صدّر الدالة بـ module.exports.`,
		Files: map[string]string{
			"package.json": `{"name":"bench-expr","type":"commonjs"}` + "\n",
			"src/expr.js": `// evalExpr(s): بتحسب تعبير حسابي فيه + - * % ^ وأقواس وسالب أحادي
function evalExpr(s) {
  // اكتب parser حقيقي هنا (ممنوع eval)
}
module.exports = { evalExpr };
`,
		},
		Visible:   map[string]string{"test/visible.test.js": visT.String()},
		Hidden:    map[string]string{"test/hidden.test.js": hid.String()},
		Ref:       map[string]string{"src/expr.js": exprRefJS},
		ReqFiles:  []string{"src/expr.js"},
		ReqExport: []string{"evalExpr"},
	}
}

// ------------------------------------------------ 3) cheapest path with at most K edges

type kEdge struct{ u, v, c int }

func kSolve(n int, edges []kEdge, src, dst, k int) int {
	const INF = int(^uint(0) >> 2)
	dist := make([]int, n)
	for i := range dist {
		dist[i] = INF
	}
	dist[src] = 0
	for step := 0; step < k; step++ {
		next := append([]int(nil), dist...)
		for _, e := range edges {
			if dist[e.u] != INF && dist[e.u]+e.c < next[e.v] {
				next[e.v] = dist[e.u] + e.c
			}
		}
		dist = next
	}
	if dist[dst] == INF {
		return -1
	}
	return dist[dst]
}

func jsEdges(edges []kEdge) string {
	parts := make([]string, len(edges))
	for i, e := range edges {
		parts[i] = fmt.Sprintf("[%d,%d,%d]", e.u, e.v, e.c)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

const kpathRefJS = `function cheapestPath(n, edges, src, dst, k) {
  const INF = Number.MAX_SAFE_INTEGER;
  let dist = new Array(n).fill(INF);
  dist[src] = 0;
  for (let step = 0; step < k; step++) {
    const next = dist.slice();
    for (const [u, v, c] of edges) {
      if (dist[u] !== INF && dist[u] + c < next[v]) next[v] = dist[u] + c;
    }
    dist = next;
  }
  return dist[dst] === INF ? -1 : dist[dst];
}
module.exports = { cheapestPath };
`

func genKPath(rnd *rand.Rand, d int) benchTask2 {
	n := 4 + d
	k := 1 + d/2
	if k < 1 {
		k = 1
	}
	density := 25 + d*2
	mk := func() []kEdge {
		edges := []kEdge{}
		for i := 0; i < n; i++ {
			for j := 0; j < n; j++ {
				if i != j && rnd.Intn(100) < density {
					edges = append(edges, kEdge{i, j, 1 + rnd.Intn(15)})
				}
			}
		}
		return edges
	}
	visE := []kEdge{{0, 1, 5}, {0, 2, 1}, {2, 1, 1}, {1, 3, 2}}
	ncase := 2 + d/4
	var hid strings.Builder
	hid.WriteString("const test = require('node:test');\nconst assert = require('node:assert');\nconst { cheapestPath } = require('../src/path.js');\n")
	for i := 0; i < ncase; i++ {
		e := mk()
		hid.WriteString(fmt.Sprintf("test('hidden %d', () => { assert.strictEqual(cheapestPath(%d, %s, 0, %d, %d), %d); });\n", i+1, n, jsEdges(e), n-1, k, kSolve(n, e, 0, n-1, k)))
	}
	return benchTask2{
		ID:     "kpath",
		Prompt: `اكتب في src/path.js function اسمها cheapestPath(n, edges, src, dst, k). الرسم موجّه: كل عنصر في edges هو [from, to, cost]. المطلوب أقل تكلفة للوصول من src لـ dst بحد أقصى k حافة. لو مفيش طريق بحد أقصى k حافة رجّع -1. صدّر الدالة بـ module.exports.`,
		Files: map[string]string{
			"package.json": `{"name":"bench-kpath","type":"commonjs"}` + "\n",
			"src/path.js": `// cheapestPath(n, edges, src, dst, k): أقل تكلفة من src لـ dst بحد أقصى k حافة
// edges عناصرها [from, to, cost] والرسم موجّه. لو مفيش طريق رجّع -1
function cheapestPath(n, edges, src, dst, k) {
  // اكتب الحل هنا
}
module.exports = { cheapestPath };
`,
		},
		Visible: map[string]string{
			"test/visible.test.js": "const test = require('node:test');\nconst assert = require('node:assert');\nconst { cheapestPath } = require('../src/path.js');\ntest('small', () => {\n  assert.strictEqual(cheapestPath(4, " + jsEdges(visE) + ", 0, 3, 2), " + strconv.Itoa(kSolve(4, visE, 0, 3, 2)) + ");\n});\n",
		},
		Hidden:    map[string]string{"test/hidden.test.js": hid.String()},
		Ref:       map[string]string{"src/path.js": kpathRefJS},
		ReqFiles:  []string{"src/path.js"},
		ReqExport: []string{"cheapestPath"},
	}
}

// ------------------------------------------------ 4) ordering puzzle with a unique solution

var orderNames = []string{"أحمد", "بسمة", "جمال", "داليا", "هالة", "كريم", "ليلى", "ماجد", "نور", "سارة", "طارق", "ياسمين", "عمر", "ريم"}

func genOrder(rnd *rand.Rand, d int) benchTask2 {
	n := 4 + d
	if n > len(orderNames) {
		n = len(orderNames)
	}
	pool := append([]string(nil), orderNames[:n]...)
	perm := append([]string(nil), pool...)
	rnd.Shuffle(len(perm), func(i, j int) { perm[i], perm[j] = perm[j], perm[i] })
	type rule struct{ a, b string }
	rules := []rule{}
	for i := 0; i+1 < len(perm); i++ { // adjacent chain forces a unique order
		rules = append(rules, rule{perm[i], perm[i+1]})
	}
	pos := map[string]int{}
	for i, nm := range perm {
		pos[nm] = i
	}
	for t := 0; t < d; t++ { // extra implied constraints (decoys that change nothing)
		i, j := rnd.Intn(len(perm)), rnd.Intn(len(perm))
		if pos[perm[i]] < pos[perm[j]] && j != i+1 {
			rules = append(rules, rule{perm[i], perm[j]})
		}
	}
	rnd.Shuffle(len(rules), func(i, j int) { rules[i], rules[j] = rules[j], rules[i] })
	jsNames := func(xs []string) string {
		q := make([]string, len(xs))
		for i, x := range xs {
			q[i] = strconv.Quote(x)
		}
		return "[" + strings.Join(q, ",") + "]"
	}
	jsRules := func(rs []rule) string {
		q := make([]string, len(rs))
		for i, x := range rs {
			q[i] = "[" + strconv.Quote(x.a) + "," + strconv.Quote(x.b) + "]"
		}
		return "[" + strings.Join(q, ",") + "]"
	}
	pool2 := append([]string(nil), pool...)
	rnd.Shuffle(len(pool2), func(i, j int) { pool2[i], pool2[j] = pool2[j], pool2[i] })
	hid := "const test = require('node:test');\nconst assert = require('node:assert');\nconst { solveOrder } = require('../src/order.js');\n" +
		fmt.Sprintf("test('hidden', () => {\n  assert.deepStrictEqual(solveOrder(%s, %s), %s);\n});\n", jsNames(pool2), jsRules(rules), jsNames(perm))
	visNames := []string{"أحمد", "بسمة", "جمال"}
	visRules := []rule{{"أحمد", "بسمة"}, {"بسمة", "جمال"}}
	vis := "const test = require('node:test');\nconst assert = require('node:assert');\nconst { solveOrder } = require('../src/order.js');\n" +
		fmt.Sprintf("test('small', () => {\n  assert.deepStrictEqual(solveOrder(%s, %s), %s);\n});\n", jsNames(visNames), jsRules(visRules), jsNames(visNames))
	return benchTask2{
		ID:     "order",
		Prompt: `اكتب في src/order.js function اسمها solveOrder(names, rules). names قائمة أسماء، وrules قائمة قيود كل قيد [a, b] معناه إن a لازم ييجي قبل b في الترتيب. المدخلات مضمونة إن ليها ترتيب واحد بس يحقق كل القيود. رجّع الترتيب ده كمصفوفة أسماء. صدّر الدالة بـ module.exports.`,
		Files: map[string]string{
			"package.json": `{"name":"bench-order","type":"commonjs"}` + "\n",
			"src/order.js": `// solveOrder(names, rules): rules عناصرها [a, b] يعني a قبل ب
// المدخلات مضمونة إن ليها حل واحد بس. رجّع الترتيب كمصفوفة
function solveOrder(names, rules) {
  // اكتب الحل هنا
}
module.exports = { solveOrder };
`,
		},
		Visible:   map[string]string{"test/visible.test.js": vis},
		Hidden:    map[string]string{"test/hidden.test.js": hid},
		Ref:       map[string]string{"src/order.js": orderRefJS},
		ReqFiles:  []string{"src/order.js"},
		ReqExport: []string{"solveOrder"},
	}
}

const orderRefJS = `function solveOrder(names, rules) {
  const indeg = {};
  const adj = {};
  for (const n of names) { indeg[n] = 0; adj[n] = []; }
  for (const [a, b] of rules) { adj[a].push(b); indeg[b]++; }
  const queue = names.filter((n) => indeg[n] === 0);
  const out = [];
  while (queue.length) {
    const n = queue.shift();
    out.push(n);
    for (const m of adj[n]) { if (--indeg[m] === 0) queue.push(m); }
  }
  return out;
}
module.exports = { solveOrder };
`

// ------------------------------------------------ 5) reasoning extras (no code)

func genReason(rnd *rand.Rand, level int) benchTask2 {
	n := 4 + level
	if n > len(orderNames) {
		n = len(orderNames)
	}
	perm := append([]string(nil), orderNames[:n]...)
	rnd.Shuffle(len(perm), func(i, j int) { perm[i], perm[j] = perm[j], perm[i] })
	var clues []string
	for i := 0; i+1 < len(perm); i++ {
		if rnd.Intn(2) == 0 {
			clues = append(clues, fmt.Sprintf("%s واقف قبل %s مباشرة", perm[i], perm[i+1]))
		} else {
			clues = append(clues, fmt.Sprintf("%s واقف في مكان قبل %s", perm[i], perm[i+1]))
		}
	}
	rnd.Shuffle(len(clues), func(i, j int) { clues[i], clues[j] = clues[j], clues[i] })
	q := rnd.Intn(len(perm))
	listed := append([]string(nil), orderNames[:n]...)
	prompt := fmt.Sprintf(`دي مسألة منطق، جاوب من غير ما تكتب أي كود.
في طابور فيه %d أشخاص: %s.
المعطيات:
- %s
المعطيات دي كفاية تحدد ترتيب الطابور كله بشكل واحد بس.
السؤال: مين الشخص رقم %d في الطابور (الأول هو رقم 1)؟
آخر سطر في ردك لازم يكون بالشكل ده بالظبط: ANSWER: الاسم`, n, strings.Join(listed, "، "), strings.Join(clues, "\n- "), q+1)
	return benchTask2{ID: "reason-order", Kind: "reason", LevelName: "استدلال", Prompt: prompt, Answer: perm[q]}
}

func genReasonMath(rnd *rand.Rand, level int) benchTask2 {
	items := 3 + rnd.Intn(5)
	discount := 5 * (1 + rnd.Intn(4))
	months := 2 + level + rnd.Intn(3)
	price := 0
	monthly := 0
	for p := 5 + rnd.Intn(40); p < 400; p++ {
		total := p * items
		disc := total * discount / 100
		if (total-disc)%months == 0 && total*discount%100 == 0 {
			price = p
			monthly = (total - disc) / months
			break
		}
	}
	if price == 0 {
		price, items, discount, months, monthly = 20, 3, 10, 3, 18
	}
	prompt := fmt.Sprintf(`دي مسألة حساب، جاوب من غير ما تكتب أي كود. ورّي خطواتك باختصار.
محل بيبيع جهاز سعره %d جنيه. عرض: لو اشتريت %d أجهزة مع بعض بياخد خصم %d%% على الإجمالي، والباقي بيتقسط على %d شهور بالتساوي من غير فوايد.
السؤال: القسط الشهري كام جنيه بالظبط؟
آخر سطر في ردك لازم يكون بالشكل ده بالظبط: ANSWER: الرقم`, price, items, discount, months)
	return benchTask2{ID: "reason-math", Kind: "reason", LevelName: "استدلال", Prompt: prompt, Answer: strconv.Itoa(monthly)}
}

var answerRe = regexp.MustCompile(`(?im)^ANSWER:\s*(.+?)\s*$`)

// reasonAnswer extracts the "ANSWER: x" line and compares it with the expected value.
func reasonAnswer(out, want string) bool {
	m := answerRe.FindStringSubmatch(out)
	if m == nil {
		return false
	}
	return strings.TrimSpace(m[1]) == strings.TrimSpace(want)
}
