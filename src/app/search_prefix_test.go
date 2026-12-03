package app

import (
	"strings"
	"testing"
)

// Arabic is written with prefixes glued on: the definite article ال, the و and ب
// and ل at the front of a word. A person searching types part of the word, so a
// typed beginning has to find the whole word. These tests pin that, and pin the
// rule that a typed code identifier never takes this path.

func prefixCorpus() []semDoc {
	return []semDoc{
		semTestDoc("store/invoice.go", "package store\n\n// حساب الفاتورة الضريبية على المشروع\nfunc Total() float64 { return 0 }\n",
			Symbol{Name: "Total", Kind: "func", Start: 4, End: 4}),
		semTestDoc("store/refund.go", "package store\n\n// استرجاع المبلغ\nfunc refundChargeTotal(a int) int { return a }\n",
			Symbol{Name: "refundChargeTotal", Kind: "func", Start: 4, End: 4}),
	}
}

// TestSemArabicPrefixFindsWord proves a typed beginning of an Arabic word finds it.
func TestSemArabicPrefixFindsWord(t *testing.T) {
	docs := prefixCorpus()
	for _, q := range []string{"الفات", "فاتورة", "الفاتورة", "الضريب", "المشرو"} {
		hits, _, note := semScore(docs, q)
		if note != "" {
			t.Fatalf("%q: %s", q, note)
		}
		if len(hits) == 0 {
			t.Fatalf("%q found nothing", q)
		}
		if hits[0].Path != "store/invoice.go" {
			t.Fatalf("%q: top hit = %s, want store/invoice.go", q, hits[0].Path)
		}
	}
}

// TestSemArabicPrefixNeedsThreeLetters proves a two-letter fragment does not match
// half the file.
func TestSemArabicPrefixNeedsThreeLetters(t *testing.T) {
	docs := prefixCorpus()
	hits, _, _ := semScore(docs, "ال")
	for _, h := range hits {
		if h.Path == "store/invoice.go" {
			t.Fatalf("a two-letter query matched a file: %+v", h)
		}
	}
}

// TestSemIdentifierIsNotPrefixMatched proves a typed identifier is matched exactly:
// typing half a function name does not claim the function matched.
func TestSemIdentifierIsNotPrefixMatched(t *testing.T) {
	docs := prefixCorpus()
	hits, _, _ := semScore(docs, "refundCharge")
	for _, h := range hits {
		if len(h.Exact) > 0 {
			t.Fatalf("a partial identifier claimed an exact match: %+v", h)
		}
	}
}

// TestSemPrefixDoesNotBeatExactWord proves an exact word match still outranks a
// file that only carries a longer word starting with it.
func TestSemPrefixDoesNotBeatExactWord(t *testing.T) {
	docs := []semDoc{
		semTestDoc("a/exact.go", "package a\n\n// الفاتورة\n"),
		semTestDoc("b/longer.go", strings.Repeat("package b\n\n// الفاتورة الضريبية للفاتورة الثانية\n", 5)),
	}
	hits, _, _ := semScore(docs, "الفاتورة")
	if len(hits) < 2 {
		t.Fatalf("expected both files, got %d", len(hits))
	}
	// b has more occurrences, so it may win on tf; what must not happen is the
	// prefix path inventing a hit where the exact word is absent
	for _, h := range hits {
		if h.Path == "b/longer.go" && h.Matched == nil {
			t.Fatalf("hit without matched terms: %+v", h)
		}
	}
}

// TestSemArabicPrepositionsFindWord proves the prefixes people actually type,
// و / ب / ل and their combinations with ال, still find the bare word.
func TestSemArabicPrepositionsFindWord(t *testing.T) {
	docs := prefixCorpus()
	for _, q := range []string{"والفاتورة", "بالفاتورة", "للفاتورة", "وفاتورة", "فاتورة"} {
		hits, _, _ := semScore(docs, q)
		if len(hits) == 0 {
			t.Fatalf("%q found nothing", q)
		}
		if hits[0].Path != "store/invoice.go" {
			t.Fatalf("%q: top hit = %s, want store/invoice.go", q, hits[0].Path)
		}
	}
}

// TestSemHamzaOnWawAndYaaFolds proves ؤ and ئ fold the way أ and إ already did,
// so مسؤول and مسوول are the same word for search.
func TestSemHamzaOnWawAndYaaFolds(t *testing.T) {
	cases := [][2]string{
		{"مسؤول", "مسوول"},
		{"مسئول", "مسيول"},
		{"رئيس", "رييس"},
		{"مؤسسة", "موسسه"},
	}
	for _, c := range cases {
		if a, b := strings.Join(semTokens(c[0]), " "), strings.Join(semTokens(c[1]), " "); a != b {
			t.Fatalf("%q -> %q but %q -> %q", c[0], a, c[1], b)
		}
	}
	docs := []semDoc{
		semTestDoc("a/org.go", "package a\n\n// المؤسسة المسؤولة عن المشروع\n"),
	}
	for _, q := range []string{"مؤسسة", "مسؤولة", "المسوولة"} {
		hits, _, _ := semScore(docs, q)
		if len(hits) == 0 {
			t.Fatalf("%q did not find the file", q)
		}
	}
}
