package app

import (
	"strings"
	"testing"
)

// The writer draws one run per text object, so the only line structure in the
// stream is the baseline of each run. These tests pin the grouping by baseline,
// the reading order inside a line, and the space that the stream does not carry.

func TestPDFLinesGroupByBaseline(t *testing.T) {
	// the stream carries each run in visual order, right to left, which is what
	// the writer emits and what this function has to undo
	runs := []pdfDrawRun{
		{y: 700, text: pdfReverseArabic("الفاتورة")}, // rightmost run of the first line
		{y: 700, text: pdfReverseArabic("حساب")},
		{y: 680, text: pdfReverseArabic("الخصم")},
		{y: 680, text: pdfReverseArabic("قبل")},
	}
	lines := pdfLinesFromRuns(runs)
	if len(lines) != 2 {
		t.Fatalf("lines = %d (%q), want 2", len(lines), lines)
	}
	if !strings.Contains(lines[0], "حساب") || !strings.Contains(lines[0], "الفاتورة") {
		t.Fatalf("first line = %q", lines[0])
	}
	if strings.Index(lines[0], "حساب") > strings.Index(lines[0], "الفاتورة") {
		t.Fatalf("first line is not in reading order: %q", lines[0])
	}
	if strings.Index(lines[1], "قبل") > strings.Index(lines[1], "الخصم") {
		t.Fatalf("second line is not in reading order: %q", lines[1])
	}
}

func TestPDFLinesInsertMissingSpaces(t *testing.T) {
	line := pdfLinesFromRuns([]pdfDrawRun{
		{y: 100, text: "drydemo"},
		{y: 100, text: pdfReverseArabic("المشروع")},
	})
	if len(line) != 1 {
		t.Fatalf("lines = %v", line)
	}
	if line[0] != "المشروع drydemo" {
		t.Fatalf("line = %q, want %q", line[0], "المشروع drydemo")
	}
}

func TestPDFBaselineFromTdAndTm(t *testing.T) {
	cases := []struct {
		content string
		want    float64
		ok      bool
	}{
		{"BT /F2 12 Tf 40.00 700.50 Td (x) Tj ET", 700.5, true},
		{"BT /F2 12 Tf 1 0 0 1 40 680.25 Tm (x) Tj ET", 680.25, true},
		{"BT /F2 12 Tf (no position) Tj ET", 0, false},
	}
	for _, c := range cases {
		got, ok := pdfBaselineY([]byte(c.content), strings.Index(c.content, "Td"))
		if c.ok && !ok {
			// the Tm case is located by its own operator
			i := strings.Index(c.content, "Tm")
			if i < 0 {
				t.Fatalf("%q: no baseline read", c.content)
			}
			got, ok = pdfBaselineY([]byte(c.content), i)
		}
		if !c.ok {
			if ok {
				t.Fatalf("%q: read a baseline that is not there: %v", c.content, got)
			}
			continue
		}
		if !ok || got != c.want {
			t.Fatalf("%q: got %v,%v want %v,true", c.content, got, ok, c.want)
		}
	}
}

func TestPDFNeedsSpace(t *testing.T) {
	if !pdfNeedsSpace("المشروع", "drydemo") {
		t.Fatal("no space between an Arabic word and a Latin one")
	}
	if pdfNeedsSpace("(", "x") || pdfNeedsSpace("x", ":") {
		t.Fatal("a space was added where punctuation already separates")
	}
	if pdfNeedsSpace("", "x") || pdfNeedsSpace("x", "") {
		t.Fatal("a space was added at the edge of a line")
	}
}
