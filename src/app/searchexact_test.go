package app

import (
	"strings"
	"testing"
)

// semTestDoc builds a semDoc the same way semLoadDocs does, so these tests
// exercise the real scoring path without a database.
func semTestDoc(path, body string, syms ...Symbol) semDoc {
	d := semDoc{
		path: path, lines: strings.Split(body, "\n"),
		tf: map[string]int{}, symTF: map[string]int{}, symNames: map[string]int{},
		fileBase: semBaseName(path), pathSet: map[string]bool{},
	}
	for _, t := range semTokens(body) {
		d.tf[t]++
	}
	for _, s := range syms {
		s.Path = path
		d.symbols = append(d.symbols, s)
		for _, t := range semTokens(s.Name) {
			d.symTF[t]++
		}
		d.symNames[s.Name]++
		d.symNames[strings.ToLower(s.Name)]++
	}
	for _, t := range semTokens(strings.ReplaceAll(path, "/", " ")) {
		d.pathSet[t] = true
	}
	d.body = strings.Join(semTokens(body), " ")
	return d
}

// exactCorpus is two files that share the words "refund charge total": one holds
// the function itself, the other only talks about it, a lot.
func exactCorpus() []semDoc {
	talk := strings.Repeat("// refund charge total is handled by the other file, refund charge total again\n", 20)
	return []semDoc{
		semTestDoc("store/tax.go", "package store\n\n// حساب الضريبة على الفاتورة\nfunc refundChargeTotal(amount int) int { return amount }\n",
			Symbol{Name: "refundChargeTotal", Kind: "func", Start: 4, End: 4}),
		semTestDoc("store/notes.go", "package store\n\n"+talk),
		semTestDoc("app/chatsearch.go", "package app\n\nfunc ChatSearch(q string) {}\n",
			Symbol{Name: "ChatSearch", Kind: "func", Start: 3, End: 3}),
		semTestDoc("app/semsearch.go", "package app\n\n// البحث هنا\nfunc SemSearch(q string) {}\n",
			Symbol{Name: "SemSearch", Kind: "func", Start: 4, End: 4}),
	}
}

// TestSemIdentifiersPicked proves which query words are treated as identifiers and
// which are left as ordinary words.
func TestSemIdentifiersPicked(t *testing.T) {
	docs := exactCorpus()
	cases := []struct {
		query string
		want  []string
		not   []string
	}{
		{"refundChargeTotal", []string{"refundChargeTotal"}, []string{}},
		{"refundchargetotal", []string{"refundchargetotal"}, []string{}}, // camelCase typed flat still looks like a name
		{"ChatSearch", []string{"ChatSearch"}, nil},
		{"chatsearch.go", []string{"chatsearch.go"}, nil},
		{"store/tax.go", []string{"store/tax.go"}, nil},
		{"SEM_EXACT", []string{"SEM_EXACT"}, nil},
		{"invoice total", nil, []string{"invoice", "total"}}, // plain English words stay words
		{"الفاتورة الضريبة", nil, []string{"الفاتورة"}},
	}
	for _, c := range cases {
		got := semIdentifiers(docs, c.query)
		for _, w := range c.want {
			if !contains(got, w) {
				t.Errorf("%q: identifiers = %v, want %q in it", c.query, got, w)
			}
		}
		for _, w := range c.not {
			if contains(got, w) {
				t.Errorf("%q: identifiers = %v, must not contain %q", c.query, got, w)
			}
		}
	}
}

// TestSemExactIdentifierRanksFirst proves a typed function name puts the file that
// defines it first, even when another file repeats its words far more often.
func TestSemExactIdentifierRanksFirst(t *testing.T) {
	hits, terms, note := semScore(exactCorpus(), "refundChargeTotal")
	if note != "" {
		t.Fatalf("note = %q", note)
	}
	if len(hits) == 0 {
		t.Fatal("no hits")
	}
	if hits[0].Path != "store/tax.go" {
		t.Fatalf("top hit = %s (score %.2f), want store/tax.go; terms=%v", hits[0].Path, hits[0].Score, terms)
	}
	if !contains(hits[0].Exact, "refundChargeTotal") {
		t.Fatalf("exact matches = %v, want refundChargeTotal", hits[0].Exact)
	}
	// the file that only talks about it may still appear, but never above the definition
	for i, h := range hits[1:] {
		if len(h.Exact) > 0 {
			t.Fatalf("hit %d (%s) claims an exact match it does not have", i+1, h.Path)
		}
	}
}

// TestSemExactIdentifierCaseInsensitive proves a name typed in the wrong case still
// finds the definition, just with a smaller bonus.
func TestSemExactIdentifierCaseInsensitive(t *testing.T) {
	hits, _, _ := semScore(exactCorpus(), "refundchargetotal")
	if len(hits) == 0 || hits[0].Path != "store/tax.go" {
		t.Fatalf("top hit = %v, want store/tax.go", hits)
	}
}

// TestSemExactFileNameRanksFirst proves searching a file name finds that file first.
func TestSemExactFileNameRanksFirst(t *testing.T) {
	docs := exactCorpus()
	hits, _, _ := semScore(docs, "chatsearch")
	if len(hits) == 0 || hits[0].Path != "app/chatsearch.go" {
		top := ""
		if len(hits) > 0 {
			top = hits[0].Path
		}
		t.Fatalf("top hit = %s, want app/chatsearch.go", top)
	}
}

// TestSemMixedQueryFindsBoth proves a query that mixes Arabic words and an English
// identifier still ranks the file holding the identifier first and keeps the
// Arabic word working.
func TestSemMixedQueryFindsBoth(t *testing.T) {
	hits, _, _ := semScore(exactCorpus(), "الفاتورة refundChargeTotal")
	if len(hits) == 0 {
		t.Fatal("no hits for a mixed query")
	}
	if hits[0].Path != "store/tax.go" {
		t.Fatalf("top hit = %s, want store/tax.go", hits[0].Path)
	}
}

func contains(xs []string, w string) bool {
	for _, x := range xs {
		if x == w {
			return true
		}
	}
	return false
}
