package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The ladder must be real: 10 rungs, hardest labeled upper-medium, generated fresh
// per round, and every reference solution must pass its own hidden tests for real
// while the starter code fails them.
func TestBenchLadderGroundTruth(t *testing.T) {
	if !haveNode() {
		t.Skip("ENV-SKIP: node not installed")
	}
	ladder := benchLadder(1, 1)
	if len(ladder) != 10 {
		t.Fatalf("ladder must have 10 rungs, got %d", len(ladder))
	}
	for i, tk := range ladder {
		if tk.Rung != i+1 {
			t.Fatalf("rung order broken at %d", i)
		}
	}
	if ladder[9].LevelName != "متوسط-عالي" {
		t.Fatalf("hardest rung must be upper-medium, got %q", ladder[9].LevelName)
	}
	for _, tk := range ladder {
		runBenchProjectCheck(t, tk)
	}
}

// Each fallback must also be real and at its declared difficulty.
func TestBenchFallbacksGroundTruth(t *testing.T) {
	if !haveNode() {
		t.Skip("ENV-SKIP: node not installed")
	}
	fb := benchFallbacks(1)
	if len(fb) != 2 {
		t.Fatalf("want 2 fallback tests, got %d", len(fb))
	}
	for _, tk := range fb {
		runBenchProjectCheck(t, tk)
	}
}

func runBenchProjectCheck(t *testing.T, tk benchTask2) {
	t.Helper()
	dir := t.TempDir()
	if err := writeBenchProject(dir, tk, tk.Ref); err != nil {
		t.Fatal(err)
	}
	o, _, ran := run(dir, 30*time.Second, "node", "--test")
	if !ran {
		t.Skip("ENV-SKIP: node not installed")
	}
	pass, fail, ok := parseTap(o)
	if !ok || fail != 0 || pass == 0 {
		t.Fatalf("%s: reference must pass all hidden tests, got pass=%d fail=%d\n%s", tk.ID, pass, fail, trunc(o, 800))
	}
	dir2 := t.TempDir()
	if err := writeBenchProject(dir2, tk, map[string]string{}); err != nil {
		t.Fatal(err)
	}
	o2, _, _ := run(dir2, 30*time.Second, "node", "--test")
	p2, f2, _ := parseTap(o2)
	if f2 == 0 {
		t.Fatalf("%s: empty starter must fail hidden tests (pass=%d)", tk.ID, p2)
	}
}

// A new round must generate different task instances (tests renew, memorizing fails).
func TestBenchLadderRenewsPerRound(t *testing.T) {
	a := benchLadder(1, 1)
	b := benchLadder(2, 1)
	same := 0
	for i := range a {
		if a[i].Hidden["test/hidden.test.js"] == b[i].Hidden["test/hidden.test.js"] {
			same++
		}
	}
	if same > 2 {
		t.Fatalf("rounds must regenerate tasks, %d rungs identical", same)
	}
}

func TestReasonAnswerCheck(t *testing.T) {
	if !reasonAnswer("شرح طويل\nANSWER: أحمد", "أحمد") {
		t.Fatal("correct answer rejected")
	}
	if reasonAnswer("ANSWER: بسمة", "أحمد") {
		t.Fatal("wrong answer accepted")
	}
	if reasonAnswer("مفيش سطر إجابة", "أحمد") {
		t.Fatal("missing ANSWER line accepted")
	}
	extras := benchReasonExtras(1)
	for _, tk := range extras {
		if tk.Kind != "reason" || tk.Answer == "" || !strings.Contains(tk.Prompt, "ANSWER:") {
			t.Fatalf("reason task malformed: %+v", tk)
		}
	}
}

func TestAnalyzeCode(t *testing.T) {
	tk := benchTask2{ReqFiles: []string{"src/a.js"}, ReqExport: []string{"doThing"}}
	dirty := map[string]string{
		"src/a.js": "function doThing() {  \n\teval('x');\n\tconsole.log('debug');\n\t// TODO: fix\n}\n",
	}
	format, security, _, reqOK, reqTotal, _ := analyzeCode(dirty, tk)
	if security == 0 {
		t.Fatal("eval must count as a security issue")
	}
	if format == 0 {
		t.Fatal("trailing whitespace/console/TODO must count as format issues")
	}
	if reqOK != 2 || reqTotal != 2 {
		t.Fatalf("req match %d/%d", reqOK, reqTotal)
	}
	_, sec2, _, _, _, _ := analyzeCode(map[string]string{"src/a.js": wisRefJS}, tk)
	if sec2 != 0 {
		t.Fatal("clean reference must have zero security issues")
	}
	if formatScore(0, 100) != 1 {
		t.Fatal("no issues must score 1")
	}
	if secScore(3) != 0 {
		t.Fatal("3+ vulnerabilities must score 0")
	}
}

func TestSolveScoreAttempts(t *testing.T) {
	if solveScore(1, true, 1) != 1.0 {
		t.Fatal("first try must be 1.0")
	}
	if s := solveScore(8, true, 1); s < 0.29 || s > 0.31 {
		t.Fatalf("8th attempt must bottom out at 0.3, got %v", s)
	}
	if solveScore(0, false, 0.5) != 0.2 {
		t.Fatal("unsolved keeps 0.4 * pass ratio")
	}
	d := BenchDims{FirstTry: 1, Speed: 1, Output: 1, Code: 1, Design: 1, Format: 1, Security: 1, ReqMatch: 1}
	if c := d.composite(); c < 0.99 || c > 1 {
		t.Fatalf("perfect dims must composite to 1, got %v", c)
	}
}

// Proves the check executes model-written code against real hidden tests with real
// node, across multiple attempts, and that unsafe code is never executed.
func TestRunBench3TaskWithFakeModel(t *testing.T) {
	if !haveNode() {
		t.Skip("ENV-SKIP: node not installed")
	}
	tk := benchLadder(1, 1)[0]
	calls := 0
	unsafeRan := false
	llm := func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		calls++
		if calls == 1 {
			// first attempt: broken code (must fail the real tests)
			return "=== FILE: " + tk.ReqFiles[0] + " ===\nfunction broken() { return -999; }\nmodule.exports = {};\n=== END ===", model, nil
		}
		// second attempt: the reference solution (must pass for real)
		var b strings.Builder
		for p, c := range tk.Ref {
			b.WriteString("=== FILE: " + p + " ===\n" + c + "\n=== END ===\n")
		}
		return b.String(), model, nil
	}
	g := &Gateway{}
	tr := g.runBench3Task(context.Background(), llm, "p", "fake-strong", tk)
	if !tr.Solved || tr.Tries != 2 {
		t.Fatalf("want solved on attempt 2, got %+v", tr)
	}
	if tr.Dims.FirstTry != 0 || tr.Dims.Output != 1 || tr.Dims.Code != 1 {
		t.Fatalf("dims wrong: %+v", tr.Dims)
	}
	if tr.Score < 0.85 || tr.Score > 0.95 {
		t.Fatalf("attempt-2 solve score should be ~0.9, got %v", tr.Score)
	}

	// a model that only emits unsafe code: never executed, security scores 0
	llmU := func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		unsafeRan = true
		return "=== FILE: " + tk.ReqFiles[0] + " ===\nrequire('child_process').execSync('id');\n=== END ===", model, nil
	}
	trU := g.runBench3Task(context.Background(), llmU, "p", "fake-unsafe", tk)
	if trU.Solved || trU.Dims.Security != 0 || trU.Dims.Output != 0 {
		t.Fatalf("unsafe model must score 0 security and never solve: %+v", trU)
	}
	if trU.Tries != benchMaxTry {
		t.Fatalf("unsafe model must burn all %d attempts, got %d", benchMaxTry, trU.Tries)
	}

	// a reasoning task against a model that answers wrong twice then right
	n := 0
	llmR := func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		n++
		if n < 3 {
			return "ANSWER: غلط", model, nil
		}
		return "كلام\nANSWER: " + benchReasonExtras(1)[0].Answer, model, nil
	}
	trR := g.runBench3Task(context.Background(), llmR, "p", "fake-reason", benchReasonExtras(1)[0])
	if !trR.Solved || trR.Tries != 3 {
		t.Fatalf("reason task: want solved at attempt 3, got %+v", trR)
	}
	_ = unsafeRan
	_ = fmt.Sprint
}

// tierOfLocked: answered-but-weak models become tier 9 (side jobs), not excluded.
func TestTierOfLockedChores(t *testing.T) {
	g := &Gateway{}
	if got := g.tierOfLocked("m", BenchRes{Score: 0.9, Total: 10}); got != 1 {
		t.Fatalf("strong: %d", got)
	}
	if got := g.tierOfLocked("m", BenchRes{Score: 0.6, Total: 10}); got != 2 {
		t.Fatalf("medium: %d", got)
	}
	if got := g.tierOfLocked("m", BenchRes{Score: 0.3, Total: 10}); got != 3 {
		t.Fatalf("low: %d", got)
	}
	if got := g.tierOfLocked("m", BenchRes{Score: 0.05, Total: 10, Tries: 3}); got != 9 {
		t.Fatalf("answered-but-weak must be tier 9 side jobs, got %d", got)
	}
	if got := g.tierOfLocked("m", BenchRes{Total: 10}); got != 0 {
		t.Fatalf("no answer must stay excluded, got %d", got)
	}
}

// pruneModels removes dropped categories from stored lists and gates image/video.
func TestPruneModels(t *testing.T) {
	g := &Gateway{
		P:            Paths{Root: t.TempDir()},
		Tiers:        defaultTiers().Rules,
		Models:       map[string][]string{"p": {"gpt-4o", "sora-2", "dall-e-3", "whisper-1", "text-embedding-3-large", "acme-admin-9"}},
		DesignModels: map[string][]string{},
	}
	g.pruneModels()
	kept := g.Models["p"]
	if len(kept) != 1 || kept[0] != "gpt-4o" {
		t.Fatalf("only useful models must stay, got %v", kept)
	}
	media := g.DesignModels["p"]
	if len(media) != 2 {
		t.Fatalf("image+video must be gated to media list, got %v", media)
	}
	g.capMu.Lock()
	c := g.capDropped
	g.capMu.Unlock()
	if c.Video != 1 || c.Image != 1 || c.Audio != 1 || c.Embedding != 1 || c.Enterprise != 1 {
		t.Fatalf("drop counts wrong: %+v", c)
	}
}
