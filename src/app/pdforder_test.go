package app

// Reading order inside one line. A page draws its words one at a time at an x
// position; the order they appear in the stream says nothing. The words have to
// be read from the right on an Arabic line, while a number keeps its own digits.

import (
	"strings"
	"testing"
)

func TestPDFReadingOrderMixedLine(t *testing.T) {
	// the date line as our writer draws it: the number on the left, the word on the right
	runs := []pdfDrawRun{
		{x: 405.20, y: 741.30, text: "23:14 03-12-2026: "},
		{x: 515.05, y: 741.30, text: pdfReverseArabic("التاريخ")}, // drawn in visual order
	}
	line := pdfReadingLineDir(runs, true) // our writer draws visual order
	if line != "التاريخ 03-12-2026: 23:14" {
		t.Fatalf("mixed line order, got %q", line)
	}
}

func TestPDFReadingOrderKeepsNumbersIntact(t *testing.T) {
	runs := []pdfDrawRun{
		{x: 100, y: 700, text: "123"},
		{x: 200, y: 700, text: "\uFE8D\uFEDF\uFEE0\uFE8E"}, // drawn alef lam lam alef
	}
	line := pdfReadingLineDir(runs, true)
	if !strings.Contains(line, "123") {
		t.Fatalf("a number must keep its digits, got %q", line)
	}
}
