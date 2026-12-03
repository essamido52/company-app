package app

// Shaping and bidi: the letters must actually join, the lam-alef ligature must
// appear, and a line must come out in visual order with numbers kept readable.

import (
	"testing"
)

func TestShapeArabicJoinsLetters(t *testing.T) {
	cases := []struct{ in, want, why string }{
		{"سلام", "\uFEB3\uFEFC\uFEE1", "س initial, then the lam-alef ligature in its final form, then م isolated"},
		{"ب", "\uFE8F", "a single letter is isolated"},
		{"بب", "\uFE91\uFE90", "first initial, second final"},
		{"ببب", "\uFE91\uFE92\uFE90", "initial, medial, final"},
		{"لا", "\uFEFB", "lam-alef ligature, isolated"},
		{"بلا", "\uFE91\uFEFC", "the ligature takes its final form after a joining letter"},
		{"مرحبا", "\uFEE3\uFEAE\uFEA3\uFE92\uFE8E", "م initial, ر final, ح initial, ب medial, ا final"},
	}
	for _, c := range cases {
		if got := shapeArabic(c.in); got != c.want {
			t.Errorf("shapeArabic(%q) = %U, want %U (%s)", c.in, []rune(got), []rune(c.want), c.why)
		}
	}
}

func TestShapeArabicBreaksAtNonArabic(t *testing.T) {
	// a space or a latin letter breaks the join: each side takes its own shape
	got := shapeArabic("ب ب")
	if got != "\uFE8F \uFE8F" {
		t.Fatalf("space must break the join, got %U", []rune(got))
	}
	got = shapeArabic("بaب")
	if got != "\uFE8F"+"a"+"\uFE8F" {
		t.Fatalf("a latin letter must break the join, got %U", []rune(got))
	}
}

func TestBidiOrderKeepsNumbersReadable(t *testing.T) {
	// "ملف 12 تقرير" in an RTL paragraph must draw as: تقرير 12 ملف
	got := bidiOrder("ملف 12 تقرير")
	want := "ريرقت" + " 12 " + "فلم"
	if got != want {
		t.Fatalf("bidiOrder = %q, want %q", got, want)
	}
	// a pure latin run inside a line keeps its own order
	got = bidiOrder("اسم API هنا")
	want = "انه API مسا"
	if got != want {
		t.Fatalf("bidiOrder latin run = %q, want %q", got, want)
	}
}

func TestShapeLineEndToEnd(t *testing.T) {
	got := shapeLine("ملف 12")
	// visual order: the number block comes first, then the shaped word
	if []rune(got)[0] != '1' {
		t.Fatalf("the number must stay readable at the start of the visual line: %U", []rune(got))
	}
	for _, r := range got {
		if r >= 0x0620 && r <= 0x064F {
			t.Fatalf("a base Arabic letter survived shaping: %U", []rune(got))
		}
	}
}
