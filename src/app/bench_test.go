package app

import (
	"os"
	"strings"
	"testing"
	"time"
)

func haveNode() bool {
	_, _, ran := run(os.TempDir(), 5*time.Second, "node", "--version")
	return ran
}

func TestParseTap(t *testing.T) {
	out := "TAP version 13\n# Subtest\nok 1 - a\nnot ok 2 - b\n# pass 7\n# fail 3\n"
	p, f, ok := parseTap(out)
	if !ok || p != 7 || f != 3 {
		t.Fatalf("parseTap = %d %d %v", p, f, ok)
	}
	if _, _, ok := parseTap("garbage"); ok {
		t.Fatal("garbage should not parse")
	}
}

// Old v1 bench.json entries have no Score: the rate must migrate from Passed/Total.
func TestBenchRateMigratesOldResults(t *testing.T) {
	old := BenchRes{Passed: 5, Total: 6}
	if r := benchRate(old); r < 0.83 || r > 0.84 {
		t.Fatalf("rate = %v", r)
	}
	if benchRate(BenchRes{Total: 6}) != 0 {
		t.Fatal("zero passed must be zero rate")
	}
	if benchRate(BenchRes{Score: 0.7, Total: 5}) != 0.7 {
		t.Fatal("score wins when present")
	}
}

func TestTierOfLockedThresholds(t *testing.T) {
	g := &Gateway{}
	if g.tierOfLocked("x", BenchRes{Passed: 5, Total: 6}) != 1 {
		t.Fatal("83% old result must be tier 1")
	}
	if g.tierOfLocked("x", BenchRes{Score: 0.79, Total: 5}) != 2 {
		t.Fatal("79% must be tier 2")
	}
	if g.tierOfLocked("x", BenchRes{Score: 0.3, Total: 5}) != 3 {
		t.Fatal("30% must be tier 3")
	}
	if g.tierOfLocked("x", BenchRes{Score: 0.1, Total: 5, Tries: 4}) != 9 {
		t.Fatal("10% but answered must be tier 9 side jobs")
	}
	if g.tierOfLocked("x", BenchRes{Score: 0, Total: 5}) != 0 {
		t.Fatal("0% and never answered must stay tier 0")
	}
}

// The hidden tests define the benchmark's ground truth: every reference solution
// must pass them, and every buggy starter must fail at least one of them.
func TestBenchTasksGroundTruth(t *testing.T) {
	if !haveNode() {
		t.Skip("ENV-SKIP: node not installed")
	}
	for _, tk := range bench2Tasks {
		t.Run(tk.ID+"/ref-passes", func(t *testing.T) {
			dir := t.TempDir()
			if err := writeBenchProject(dir, tk, tk.Ref); err != nil {
				t.Fatal(err)
			}
			o, _, ran := run(dir, 30*time.Second, "node", "--test")
			if !ran {
				t.Fatal("node --test did not run")
			}
			p, f, ok := parseTap(o)
			if !ok || f != 0 || p == 0 {
				t.Fatalf("reference solution must pass all tests: pass=%d fail=%d\n%s", p, f, o)
			}
		})
		t.Run(tk.ID+"/starter-fails", func(t *testing.T) {
			dir := t.TempDir()
			if err := writeBenchProject(dir, tk, nil); err != nil {
				t.Fatal(err)
			}
			o, _, ran := run(dir, 30*time.Second, "node", "--test")
			if !ran {
				t.Fatal("node --test did not run")
			}
			p, f, ok := parseTap(o)
			if !ok {
				return // crash of the stub counts as failing
			}
			if f == 0 && p > 0 {
				t.Fatalf("buggy starter passed everything: the task does not discriminate (pass=%d)", p)
			}
		})
	}
}

// A model may only write under src/: test files and package.json stay ours.
// This is the same combined check runBench2Task applies.
func benchPathAllowed(p string) bool {
	return benchPathRe.MatchString(p) && !strings.Contains(p, "..")
}

func TestBenchPathFilter(t *testing.T) {
	bad := []string{"test/x.test.js", "package.json", "../evil.js", "src/../../x", "", "src"}
	for _, p := range bad {
		if benchPathAllowed(p) {
			t.Fatalf("path should be rejected: %q", p)
		}
	}
	if !benchPathAllowed("src/a/b.js") {
		t.Fatal("src/a/b.js must be allowed")
	}
}

// Useless models (audio/embedding/moderation) are dropped at fetch time; image/video
// models are gated into the media list (design/marketing only), never the code pool.
func TestFilterUsefulAtFetch(t *testing.T) {
	g := &Gateway{Tiers: defaultTiers().Rules, Models: map[string][]string{}, DesignModels: map[string][]string{}}
	in := []string{"gpt-4o", "dall-e-3", "whisper-1", "text-embedding-3-large", "deepseek-v3", "sora-2", "tts-1-hd"}
	got, media := g.filterUseful(in)
	want := map[string]bool{"gpt-4o": true, "deepseek-v3": true}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for _, m := range got {
		if !want[m] {
			t.Fatalf("unexpected survivor %q", m)
		}
	}
	wantMedia := map[string]bool{"dall-e-3": true, "sora-2": true}
	if len(media) != len(wantMedia) {
		t.Fatalf("media gated %v", media)
	}
	for _, m := range media {
		if !wantMedia[m] {
			t.Fatalf("unexpected media model %q", m)
		}
	}
	if len(in) != 7 {
		t.Fatal("input slice must not lose entries")
	}
}
