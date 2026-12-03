package app

import (
	"strconv"
	"strings"
	"testing"
)

// Noisy tool output (blank lines, repeated log lines) shrinks, and the real
// before/after sizes are what get reported.
func TestCompressCollapsesNoiseAndMeasures(t *testing.T) {
	var b strings.Builder
	b.WriteString("== build log ==\n")
	for i := 0; i < 200; i++ {
		b.WriteString("ok   companyapp/app  0.01s\n")
		b.WriteString("\n\n\n")
	}
	b.WriteString("FAIL: TestSomething failed\n")
	src := b.String()
	out, before, after := compressText(src, toolResultMaxChars)
	if before != len(src) {
		t.Fatalf("before=%d len=%d", before, len(src))
	}
	if after >= before/2 {
		t.Fatalf("noise barely compressed: %d -> %d", before, after)
	}
	if !strings.Contains(out, "FAIL: TestSomething failed") {
		t.Fatal("the important line was lost")
	}
	if strings.Count(out, "\n\n\n") > 0 {
		t.Fatal("triple blank lines survived")
	}
}

// A huge result is cut to the cap with an explicit marker, keeping head and tail.
func TestCompressCapsHugeResult(t *testing.T) {
	var b strings.Builder
	b.WriteString("START\n")
	for i := 0; i < 5000; i++ {
		b.WriteString("سطر رقم " + strconv.Itoa(i) + " فيه تفاصيل مختلفة\n")
	}
	b.WriteString("END\n")
	src := b.String()
	out, before, after := compressText(src, toolResultMaxChars)
	if after > toolResultMaxChars+200 {
		t.Fatalf("cap not applied: %d", after)
	}
	if before <= after {
		t.Fatalf("nothing measured: %d -> %d", before, after)
	}
	if !strings.Contains(out, "START") || !strings.Contains(out, "END") {
		t.Fatal("head or tail lost")
	}
	if !strings.Contains(out, "اتشال") {
		t.Fatal("no cut marker")
	}
}

// Real code must survive untouched: compression may not mangle source.
func TestCompressLeavesNormalCodeAlone(t *testing.T) {
	src := "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"hi\")\n}\n"
	out, before, after := compressText(src, toolResultMaxChars)
	if out != strings.TrimSpace(src) {
		t.Fatalf("code changed: %q", out)
	}
	if after > before {
		t.Fatalf("size grew: %d -> %d", before, after)
	}
}

// Stats come from the recorded rows, not from an assumption.
func TestCompressStatsAreMeasured(t *testing.T) {
	g := testGW(t)
	noisy := "a\n\n\n\nb\nb\nb\nb\n"
	g.compressAndLog("tool:x", noisy, toolResultMaxChars)
	g.compressAndLog("tool:y", strings.Repeat("z", 20000), toolResultMaxChars)
	st := g.compressStats()
	if st["runs"].(int) != 2 {
		t.Fatalf("runs: %v", st["runs"])
	}
	before := st["chars_before"].(int)
	after := st["chars_after"].(int)
	saved := st["saved"].(int)
	if before <= 0 || after <= 0 || saved != before-after {
		t.Fatalf("stats inconsistent: %v", st)
	}
	pct := st["saved_pct"].(float64)
	if pct <= 0 || pct >= 100 {
		t.Fatalf("saved pct out of range: %v", pct)
	}
}
