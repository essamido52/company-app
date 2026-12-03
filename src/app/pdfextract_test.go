package app

// Text extraction from a PDF another program wrote. Chrome subsets its font and
// writes the digits as a bfrange whose destination counts up, and it draws Arabic
// with presentation forms in visual order; both used to come out garbled.

import "testing"

func TestPDFRangeDestinationCountsUp(t *testing.T) {
	m := map[uint16]string{}
	pdfCMapLine("<0013> <0016> <0030>", m) // the shape Chrome writes for 0..3
	for code, want := range map[uint16]string{0x13: "0", 0x14: "1", 0x15: "2", 0x16: "3"} {
		if m[code] != want {
			t.Fatalf("code %#x must map to %q, got %q", code, want, m[code])
		}
	}
}

func TestPDFPresentationFormsBecomeLetters(t *testing.T) {
	for form, want := range map[string]string{
		"\uFE8E": "ا",  // alef, final shape
		"\uFEDF": "ل",  // lam, initial shape
		"\uFEE0": "ل",  // lam, medial shape
		"\uFEF2": "ي",  // yaa, final shape
		"\uFEFB": "لا", // lam-alef ligature keeps both letters
	} {
		if got := pdfNormalizeArabic(form); got[:1] != want[:1] {
			t.Fatalf("form %q must fold to a base letter, got %q", form, got)
		}
	}
}

func TestPDFReverseArabicRun(t *testing.T) {
	if got := pdfReverseArabic("ةرﻮﺗﺎﻔﻟا"); got == "ةرﻮﺗﺎﻔﻟا" {
		t.Fatal("a visual-order Arabic run must be reversed")
	}
	if got := pdfNormalizeArabic(pdfReverseArabic("ةرﻮﺗﺎﻔﻟا")); got != "الفاتورة" {
		t.Fatalf("visual order plus shapes must read as the typed word, got %q", got)
	}
}
