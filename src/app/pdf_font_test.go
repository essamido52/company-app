package app

import (
	"strings"
	"testing"
)

func TestEmbeddedArabicFontParses(t *testing.T) {
	tables, err := pdfFontReady()
	if err != nil {
		t.Fatalf("embedded font must be usable: %v", err)
	}
	for _, need := range []string{"cmap", "glyf", "loca", "hmtx", "head", "maxp"} {
		if len(tables[need]) == 0 {
			t.Fatalf("missing table %s", need)
		}
	}
	if len(pdfArabicFont) < 50000 {
		t.Fatalf("embedded font looks truncated: %d bytes", len(pdfArabicFont))
	}
	if !strings.Contains(pdfArabicFontName, "Arabic") || !strings.Contains(pdfArabicFontLicense, "Open Font") {
		t.Fatal("font name and licence must be recorded for the help text")
	}
}

func TestSfntRejectsGarbage(t *testing.T) {
	if _, err := sfntTables([]byte("not a font at all")); err == nil {
		t.Fatal("garbage must be refused")
	}
	if _, err := sfntTables(nil); err == nil {
		t.Fatal("empty input must be refused")
	}
}

func TestCMapMapsArabicAndLatin(t *testing.T) {
	tables, err := pdfFontReady()
	if err != nil {
		t.Fatal(err)
	}
	cm, err := parseCMap(tables["cmap"])
	if err != nil {
		t.Fatalf("cmap must parse: %v", err)
	}
	// Noto Naskh Arabic carries Arabic letters, Arabic-Indic digits and basic
	// punctuation, but no Latin letters: this font really has no 'A'.
	for _, r := range []rune{'ا', 'ب', 'م', 'ي', '٠', '١', '1', ' ', '.'} {
		if _, err := cm.glyph(r); err != nil {
			t.Fatalf("run %q should be mapped: %v", r, err)
		}
	}
	for _, r := range []rune{'A', 'z', '\uE000'} {
		if _, err := cm.glyph(r); err == nil {
			t.Fatalf("%q must be refused by this font, never printed as a box", r)
		}
	}
	if len(cm.m) < 300 {
		t.Fatalf("cmap looks too small for an Arabic font: %d runes", len(cm.m))
	}
}
