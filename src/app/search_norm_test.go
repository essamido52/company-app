package app

import (
	"fmt"
	"strings"
	"testing"
	"unicode"
)

// The shapes below are the ones that actually break Arabic search in practice:
// a word stretched with tatweel, a number typed with Arabic-Indic digits, and a
// word copied out of a PDF as shaped presentation forms. Each one has to fold to
// the same tokens as the plain spelling, otherwise the user types a word they can
// see on the screen and gets nothing back.

// oldSemNormRune is the normalisation that shipped before this change: hamza,
// taa marbuta and alef maqsura only. It exists so the recall numbers below are
// measured against the real previous behaviour instead of a guess.
func oldSemNormRune(r rune) rune {
	switch r {
	case 'أ', 'إ', 'آ', 'ٱ':
		return 'ا'
	case 'ى':
		return 'ي'
	case 'ة':
		return 'ه'
	}
	return r
}

// oldTokens reproduces semTokens as it behaved before the change, with the given
// letter folding: no tatweel skip, no digit folding, no presentation forms.
func oldTokens(norm func(rune) rune, s string) []string {
	var out []string
	var b strings.Builder
	flush := func() {
		if b.Len() == 0 {
			return
		}
		t := b.String()
		b.Reset()
		if len([]rune(t)) < 2 || semStop[t] {
			return
		}
		out = append(out, t)
	}
	prevLower := false
	for _, r := range s {
		if r >= 0x064B && r <= 0x0652 {
			continue
		}
		lr := unicode.ToLower(norm(r))
		if unicode.IsLetter(lr) || unicode.IsDigit(lr) {
			if unicode.IsUpper(r) && prevLower {
				flush()
			}
			b.WriteRune(lr)
			prevLower = unicode.IsLower(r) || unicode.IsDigit(r)
			continue
		}
		flush()
		prevLower = false
	}
	flush()
	return out
}

// shaped turns a plain Arabic word into the presentation forms a PDF carries:
// every letter in its isolated form, and lam + alef as one ligature. It uses the
// real shaping tables, so the test cannot drift from what the writer emits.
func shaped(s string) string {
	rs := []rune(s)
	var b strings.Builder
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if r == 'ل' && i+1 < len(rs) {
			if lig, ok := lamAlef[rs[i+1]]; ok {
				b.WriteRune(lig[0])
				i++
				continue
			}
		}
		if f, ok := arabicForms[r]; ok && f[0] != 0 {
			b.WriteRune(f[0])
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// searchCorpus is a small set of files that look like what the app searches: Go
// code with English identifiers, Arabic comments, and Arabic text that came out
// of a PDF.
var searchCorpus = []string{
	"package store\n\n// حساب الضريبة على الفاتورة قبل الخصم\nfunc Tax(invoice float64) float64 { return invoice * 0.14 }\n",
	"package store\n\n// حســـاب الضريبة على الفاتورة رقم ٤٢٧ قبل الخصم\nfunc TaxOld() {}\n",
	"package store\n\n// " + shaped("الفاتورة رقم ٤٢٧") + "\n",
	"package store\n\nfunc refundChargeTotal(amount int) int { return amount }\n\nfunc refundPartial(a int) int { return a }\n",
}

// TestSemNormalisationFoldsShapes proves the three new folds on the real token
// function: tatweel, Arabic-Indic digits and presentation forms.
func TestSemNormalisationFoldsShapes(t *testing.T) {
	want := strings.Join(semTokens("حساب الضريبة على الفاتورة 427"), " ")
	cases := map[string]string{
		"tatweel":            "حســـاب الضريبة على الفاتورة 427",
		"arabic-indic":       "حساب الضريبة على الفاتورة ٤٢٧",
		"extended-indic":     "حساب الضريبة على الفاتورة ۴۲۷",
		"presentation-forms": shaped("حساب الضريبة على الفاتورة") + " 427",
	}
	for name, in := range cases {
		if got := strings.Join(semTokens(in), " "); got != want {
			t.Errorf("%s: tokens = %q, want %q", name, got, want)
		}
	}
}

// TestSemLamAlefLigatureSplits proves the lam-alef ligature becomes two letters,
// so a word copied with the ligature still matches the typed spelling.
func TestSemLamAlefLigatureSplits(t *testing.T) {
	got := semTokens(shaped("السلام"))
	if len(got) != 1 {
		t.Fatalf("tokens = %v, want one token", got)
	}
	if got[0] != semTokens("السلام")[0] {
		t.Fatalf("ligature token = %q, want %q", got[0], semTokens("الفاتورة")[0])
	}
	if !strings.Contains(got[0], "لا") {
		t.Fatalf("ligature should expand to lam + alef, got %q", got[0])
	}
}

// TestSemSearchRecallBeforeAfter measures recall over the corpus with the old and
// the new normalisation and fails if the new one is worse. The numbers it prints
// are the before/after figure reported for this change.
func TestSemSearchRecallBeforeAfter(t *testing.T) {
	type q struct {
		text string
		want int // index of the file it must find
	}
	queries := []q{
		{"حساب الضريبة", 0},      // plain spelling: worked before, must still work
		{"حســـاب", 1},           // stretched with tatweel
		{"الفاتورة ٤٢٧", 1},      // digits typed in Arabic-Indic, file has ٤٢٧
		{"الفاتورة 427", 2},      // digits typed ASCII, file is shaped presentation forms
		{"الفاتورة رقم", 2},      // shaped PDF text
		{"refundChargeTotal", 3}, // exact identifier
		{"refundPartial", 3},     // a second identifier in the same file
	}
	oldHit, newHit := 0, 0
	for _, qq := range queries {
		oldToks := oldTokens(oldSemNormRune, qq.text)
		newToks := semTokens(qq.text)
		oldDoc := strings.Join(oldTokens(oldSemNormRune, searchCorpus[qq.want]), " ")
		newDoc := strings.Join(semTokens(searchCorpus[qq.want]), " ")
		oldOK, newOK := allIn(oldToks, oldDoc), allIn(newToks, newDoc)
		if oldOK {
			oldHit++
		}
		if newOK {
			newHit++
		}
		t.Logf("%-20q file=%d before=%v after=%v", qq.text, qq.want, oldOK, newOK)
	}
	report := fmt.Sprintf("recall: before %d/%d (%.0f%%), after %d/%d (%.0f%%)",
		oldHit, len(queries), 100*float64(oldHit)/float64(len(queries)),
		newHit, len(queries), 100*float64(newHit)/float64(len(queries)))
	t.Log(report)
	t.Logf("RECALL_SUMMARY %s", report)
	if newHit < oldHit {
		t.Fatalf("recall dropped: before %d, after %d", oldHit, newHit)
	}
	if newHit != len(queries) {
		t.Fatalf("recall after = %d/%d, want all of them", newHit, len(queries))
	}
}

func allIn(needles []string, hay string) bool {
	if len(needles) == 0 {
		return false
	}
	set := map[string]bool{}
	for _, w := range strings.Fields(hay) {
		set[w] = true
	}
	for _, n := range needles {
		if !set[n] {
			return false
		}
	}
	return true
}

// TestSemInvisibleMarks proves how the bidi and zero-width marks that PDF text
// carries are handled: inside a word they are dropped without splitting it, and
// between an Arabic and a Latin word they act as the space the extractor lost.
func TestSemInvisibleMarks(t *testing.T) {
	plain := strings.Join(semTokens("المشروع"), " ")
	for _, mark := range []rune{0x200E, 0x200F, 0x202A, 0x202C, 0x2066, 0x200B, 0xFEFF} {
		in := "المش" + string(mark) + "روع"
		if got := strings.Join(semTokens(in), " "); got != plain {
			t.Errorf("mark U+%04X inside a word: tokens = %q, want %q", mark, got, plain)
		}
	}
	// a mark standing where a space was lost must keep the two words apart
	got := semTokens("Zaynox\u202cتقرير")
	if len(got) != 2 || got[0] != "zaynox" || got[1] != "تقرير" {
		t.Fatalf("mark between scripts: tokens = %q, want [zaynox تقرير]", got)
	}
}
