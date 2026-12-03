package app

// Stream 4, item 21: search inside a project's files from inside the app.
// The scoring is lexical: tf-idf over words, a boost for symbol names and file
// paths, and an exact-phrase bonus. All of it runs in this process on text that
// is already on disk. There are no embeddings, no vector store and no model call
// anywhere in this file, and the response says so in plain words.

import (
	"bytes"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const semSearchMethod = "tf-idf محلي على كلمات الملفات، مع دفعة لأسماء الدوال والمسارات. مفيش embeddings ومفيش موديل."

const (
	semMaxFiles = 300
	semMaxBytes = 512 << 10
	semSnippet  = 420
)

var semStop = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "this": true, "that": true, "from": true,
	"are": true, "was": true, "you": true, "not": true, "but": true, "all": true, "can": true,
	"func": true, "var": true, "const": true, "return": true, "package": true, "import": true,
	"من": true, "في": true, "على": true, "عن": true, "الى": true, "إلى": true, "هو": true, "هي": true,
	"ان": true, "أن": true, "إن": true, "لا": true, "ما": true, "مع": true, "ده": true, "دي": true,
	"دا": true, "او": true, "أو": true, "و": true, "ال": true, "كل": true, "بس": true,
}

// semNormRune folds the Arabic letter shapes that people type differently, so a
// search for "ميزه" still finds "ميزة" and "احمد" finds "أحمد". It also folds the
// Arabic-Indic digits to ASCII and turns any presentation form (the shaped letters
// a PDF or a copied page carries) back into its base letter, so pasted text
// searches like typed text.
func semNormRune(r rune) rune {
	if b, ok := semFormBase[r]; ok { // a shaped letter stands for its base letter
		r = b
	}
	switch r {
	case 'أ', 'إ', 'آ', 'ٱ':
		return 'ا'
	case 'ؤ':
		return 'و'
	case 'ئ':
		return 'ي'
	case 'ى':
		return 'ي'
	case 'ة':
		return 'ه'
	}
	if r >= 0x0660 && r <= 0x0669 { // ٠-٩
		return '0' + (r - 0x0660)
	}
	if r >= 0x06F0 && r <= 0x06F9 { // ۰-۹
		return '0' + (r - 0x06F0)
	}
	return r
}

// semFormBase is the inverse of the shaping table: every presentation form points
// back at the base letter it came from, built from arabicForms so there is no
// second list to keep in sync. Lam-alef ligatures point at lam, and semTokens
// inserts the alef after them.
var semFormBase = func() map[rune]rune {
	m := map[rune]rune{}
	for base, forms := range arabicForms {
		for _, f := range forms {
			if f != 0 {
				m[f] = base
			}
		}
	}
	for _, lig := range lamAlef {
		for _, f := range lig {
			if f != 0 {
				m[f] = 'ل'
			}
		}
	}
	return m
}()

// semLamAlefForms are the ligature forms that stand for lam + alef.
var semLamAlefForms = func() map[rune]bool {
	m := map[rune]bool{}
	for _, lig := range lamAlef {
		for _, f := range lig {
			if f != 0 {
				m[f] = true
			}
		}
	}
	return m
}()

// semTokens splits text into comparable words: lowercase, Arabic letters folded,
// diacritics dropped, stop words and one-letter noise removed.
func semTokens(s string) []string {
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
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if r >= 0x064B && r <= 0x0652 { // tashkeel
			continue
		}
		if semInvisible(r) {
			// A mark inside a word is noise and must not split it. A mark between
			// two scripts is where the extractor dropped a space, so it separates.
			if i > 0 && i+1 < len(rs) && semSameScript(rs[i-1], rs[i+1]) {
				continue
			}
			flush()
			prevLower = false
			continue
		}
		if r == 0x0640 { // tatweel: a stretch mark, not a letter
			continue
		}
		if semLamAlefForms[r] { // lam-alef ligature stands for two letters
			b.WriteRune('ل')
			b.WriteRune('ا')
			prevLower = false
			continue
		}
		lr := unicode.ToLower(semNormRune(r))
		if unicode.IsLetter(lr) || unicode.IsDigit(lr) {
			if unicode.IsUpper(r) && prevLower { // refundCharge -> refund + charge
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

type semDoc struct {
	path     string
	lines    []string
	tf       map[string]int
	symTF    map[string]int
	symNames map[string]int // exact symbol names in this file, so a typed identifier matches exactly
	fileBase string         // file name without extension, for a search by file name
	pathSet  map[string]bool
	body     string // normalized text of the whole file, for the phrase bonus
	symbols  []Symbol
}

// semPrefixMin is the shortest query word allowed to match as a prefix. Two
// letters match too much to be useful.
const semPrefixMin = 3

// semArticleForms lists the spellings a query word can take against a word in the
// text: as typed, with the definite article in front, and with it taken off. The
// first form is the word itself, the later ones are alternative spellings, so a
// token that equals them exactly still counts.
func semArticleForms(term string) []string {
	forms := []string{term}
	seen := map[string]bool{term: true}
	add := func(f string) bool {
		if len([]rune(f)) < semPrefixMin || seen[f] {
			return false
		}
		seen[f] = true
		forms = append(forms, f)
		return true
	}
	prefixes := []string{"وال", "بال", "لل", "فال", "كال", "ال", "و", "ب", "ل"}
	// Two passes are enough to cover the shapes people type: the word with a
	// preposition in front, and the word with one taken off, including ل + ال
	// which becomes لل in writing.
	for pass := 0; pass < 2; pass++ {
		for _, t := range append([]string(nil), forms...) {
			for _, pre := range prefixes {
				add(pre + t)
				if strings.HasPrefix(t, pre) {
					add(strings.TrimPrefix(t, pre))
				}
			}
		}
	}
	return forms
}

// prefixHits counts how often words in this file start with the query word, and
// also with the word behind a definite article, so "فاتورة" finds "الفاتورة" and
// "الفات" finds it too. Identifiers never take this path: a typed function name
// has to match exactly.
func (d semDoc) prefixHits(term string) (int, bool) {
	if len([]rune(term)) < semPrefixMin {
		return 0, false
	}
	forms := semArticleForms(term)
	total := 0
	for tok, n := range d.tf {
		for i, f := range forms {
			if strings.HasPrefix(tok, f) && (tok != f || i > 0) {
				total += n
				break
			}
		}
		if total > 200 {
			break
		}
	}
	for tok, n := range d.symTF {
		for i, f := range forms {
			if strings.HasPrefix(tok, f) && (tok != f || i > 0) {
				total += n
				break
			}
		}
	}
	return total, total > 0
}

type semHit struct {
	Path     string   `json:"path"`
	Line     int      `json:"line"`
	Symbol   string   `json:"symbol,omitempty"`
	Kind     string   `json:"kind,omitempty"`
	Score    float64  `json:"score"`
	Matched  []string `json:"matched_terms"`
	Exact    []string `json:"exact_matches,omitempty"` // identifiers or file names that matched exactly, not by word
	Snippet  string   `json:"snippet"`
	FileLine int      `json:"file_lines"`
}

type semResponse struct {
	Project     string   `json:"project"`
	Query       string   `json:"query"`
	Terms       []string `json:"terms"`
	Identifiers []string `json:"identifiers,omitempty"` // query words treated as code identifiers or file names
	Results     []semHit `json:"results"`
	Files       int      `json:"files_searched"`
	Indexed     int      `json:"indexed_files"`
	Stale       int      `json:"stale_files"`
	AutoIndexed bool     `json:"auto_indexed"`
	Method      string   `json:"method"`
	Note        string   `json:"note,omitempty"`
	Ms          int64    `json:"elapsed_ms"`
}

// semLoadDocs reads the files the project index knows about. The index (the
// files table) decides which files exist; the content is read fresh from disk,
// and files whose hash no longer matches the index are counted as stale so the
// caller knows the index needs a refresh.
func (g *Gateway) semLoadDocs(project, dir, prefix string) (docs []semDoc, indexed, stale int, auto bool, err error) {
	if g.Mem == nil {
		return nil, 0, 0, false, errors.New("الذاكرة مش شغالة")
	}
	list := func() ([]string, []string, error) {
		rows, qerr := g.Mem.DB.Query(`SELECT path,hash FROM files WHERE project=? ORDER BY path`, project)
		if qerr != nil {
			return nil, nil, qerr
		}
		defer rows.Close()
		var ps, hs []string
		for rows.Next() {
			var p, h string
			if rows.Scan(&p, &h) != nil {
				continue
			}
			ps, hs = append(ps, p), append(hs, h)
		}
		return ps, hs, rows.Err()
	}
	paths, hashes, err := list()
	if err != nil {
		return nil, 0, 0, false, err
	}
	if len(paths) == 0 {
		if _, err = g.Mem.IndexProject(project, dir); err != nil {
			return nil, 0, 0, false, err
		}
		auto = true
		if paths, hashes, err = list(); err != nil {
			return nil, 0, 0, true, err
		}
	}
	indexed = len(paths)

	syms, _ := g.Mem.Symbols(project, "")
	byPath := map[string][]Symbol{}
	for _, s := range syms {
		byPath[s.Path] = append(byPath[s.Path], s)
	}

	for i, p := range paths {
		if len(docs) >= semMaxFiles {
			break
		}
		if prefix != "" && !strings.HasPrefix(p, prefix) {
			continue
		}
		full, jerr := safeJoin(dir, p)
		if jerr != nil {
			continue
		}
		b, rerr := os.ReadFile(full)
		if rerr != nil {
			continue
		}
		if bytes.IndexByte(b[:min(len(b), 4096)], 0) >= 0 { // binary
			continue
		}
		if len(b) > semMaxBytes {
			b = b[:semMaxBytes]
		}
		if i < len(hashes) && sha(b) != hashes[i] {
			stale++
		}
		d := semDoc{path: p, lines: strings.Split(string(b), "\n"), tf: map[string]int{}, symTF: map[string]int{}, symNames: map[string]int{}, fileBase: semBaseName(p), pathSet: map[string]bool{}}
		for _, t := range semTokens(string(b)) {
			d.tf[t]++
		}
		for _, s := range byPath[p] {
			for _, t := range semTokens(s.Name) {
				d.symTF[t]++
			}
			d.symNames[s.Name]++
			d.symNames[strings.ToLower(s.Name)]++
		}
		for _, t := range semTokens(strings.ReplaceAll(p, "/", " ")) {
			d.pathSet[t] = true
		}
		d.body = strings.Join(semTokens(string(b)), " ")
		d.symbols = byPath[p]
		docs = append(docs, d)
	}
	return docs, indexed, stale, auto, nil
}

// semBestSnippet picks the line that matches the most query words, keeps two
// lines of context around it, and names the function that line belongs to.
func semBestSnippet(d semDoc, terms []string, phrase string) (int, string) {
	best, bestLine := -1, 0
	phraseLine := 0
	for i, l := range d.lines {
		low := strings.Join(semTokens(l), " ")
		if phrase != "" && phraseLine == 0 && strings.Contains(low, phrase) {
			phraseLine = i + 1
		}
		n := 0
		for _, t := range terms {
			if strings.Contains(low, t) {
				n++
			}
		}
		if n > best {
			best, bestLine = n, i+1
		}
	}
	if phraseLine > 0 {
		bestLine = phraseLine
	}
	if bestLine < 1 {
		bestLine = 1
	}
	from := bestLine - 3
	if from < 0 {
		from = 0
	}
	to := bestLine + 2
	if to > len(d.lines) {
		to = len(d.lines)
	}
	snip := strings.Join(d.lines[from:to], "\n")
	return bestLine, trunc(strings.TrimSpace(snip), semSnippet)
}

// semSameScript reports whether two characters belong to the same writing system,
// which is what tells an invisible mark inside a word from one standing in for a
// space between an Arabic and a Latin word.
func semSameScript(a, b rune) bool {
	ar := func(r rune) bool {
		return r >= 0x0600 && r <= 0x06FF || r >= 0x0750 && r <= 0x077F ||
			r >= 0xFB50 && r <= 0xFDFF || r >= 0xFE70 && r <= 0xFEFF
	}
	if ar(a) != ar(b) {
		return false
	}
	return unicode.IsLetter(a) || unicode.IsDigit(a)
}

// semInvisible reports the characters that carry no sound but break a word when
// text is copied out of a PDF: bidi controls, zero-width joiners and the byte
// order mark. They are dropped without splitting the word, because the letters on
// either side belong together.
func semInvisible(r rune) bool {
	switch r {
	case 0x061C, 0x200B, 0x200C, 0x200D, 0x200E, 0x200F, 0xFEFF:
		return true
	}
	return r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069
}

// semBaseName is the file name without its extension, so a search for
// "chatsearch" finds chatsearch.go.
func semBaseName(p string) string {
	b := filepath.Base(p)
	return strings.TrimSuffix(b, filepath.Ext(b))
}

// semExactBonus is what an exact identifier or file name match is worth. It sits
// above any tf-idf score a file can reach, because when somebody types a function
// name they want that function, not a file that talks about it.
const semExactBonus = 25.0

// semIdentifiers picks the query words that are code identifiers or file names
// rather than ordinary words: they carry an underscore, a dot, a slash, a dash or
// a digit, they are camelCase, they are ALLCAPS, or they are exactly the name of a
// symbol or file in the project. Those get matched exactly instead of by word, so
// "refundChargeTotal" cannot be satisfied by a file that only says "refund".
func semIdentifiers(docs []semDoc, query string) []string {
	syms := map[string]bool{}
	for _, d := range docs {
		for _, s := range d.symbols {
			syms[strings.ToLower(s.Name)] = true
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, w := range strings.Fields(query) {
		if seen[w] || !semIdentShaped(w) && !syms[strings.ToLower(w)] {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	return out
}

// semIdentShaped reports whether a word looks like a code identifier rather than a
// natural-language word.
func semIdentShaped(w string) bool {
	if w == "" {
		return false
	}
	if strings.ContainsAny(w, "_./\\-#$@:") {
		return true
	}
	rs := []rune(w)
	upper, digit := 0, 0
	for i, r := range rs {
		if unicode.IsDigit(r) {
			digit++
		}
		if unicode.IsUpper(r) {
			upper++
			if i > 0 {
				return true // camelCase
			}
		}
	}
	if digit > 0 && len(rs) > 2 {
		return true
	}
	return upper == len(rs) && len(rs) >= 3 // ALLCAPS constant
}

func semScore(docs []semDoc, query string) ([]semHit, []string, string) {
	terms := semTokens(query)
	if len(terms) == 0 {
		return nil, nil, "مفيش كلمات مفهومة في البحث"
	}
	var uniq []string
	seen := map[string]bool{}
	for _, t := range terms {
		if !seen[t] {
			seen[t] = true
			uniq = append(uniq, t)
		}
	}
	df := map[string]int{}
	for _, d := range docs {
		for _, t := range uniq {
			if d.tf[t] > 0 || d.symTF[t] > 0 || d.pathSet[t] {
				df[t]++
			}
		}
	}
	n := float64(len(docs))
	phrase := strings.Join(terms, " ")
	idents := semIdentifiers(docs, query)

	hits := []semHit{}
	for _, d := range docs {
		score := 0.0
		matched := []string{}
		identSet := map[string]bool{}
		for _, w := range idents {
			identSet[strings.ToLower(w)] = true
		}
		for _, t := range uniq {
			idf := math.Log(1 + n/(1+float64(df[t])))
			got := false
			if tf := d.tf[t]; tf > 0 {
				score += idf * (1 + math.Log(float64(tf)))
				got = true
			} else if !identSet[t] {
				if ph, ok := d.prefixHits(t); ok { // a typed beginning of a word still finds it
					score += 0.35 * idf * (1 + math.Log(float64(ph)))
					got = true
				}
			}
			if tf := d.symTF[t]; tf > 0 { // a word in a function name says more than the same word in a comment
				score += 2 * idf * (1 + math.Log(float64(tf)))
				got = true
			}
			if d.pathSet[t] {
				score += 1.5 * idf
				got = true
			}
			if got {
				matched = append(matched, t)
			}
		}
		exact := []string{}
		for _, w := range idents {
			switch {
			case d.symNames[w] > 0: // the exact symbol lives here
				score += semExactBonus
				exact = append(exact, w)
			case d.symNames[strings.ToLower(w)] > 0: // same name, typed in another case
				score += semExactBonus / 2
				exact = append(exact, strings.ToLower(w))
			}
			if d.fileBase != "" && (w == d.fileBase || strings.EqualFold(w, d.fileBase)) {
				score += semExactBonus / 2
				exact = append(exact, d.fileBase)
			}
		}
		if score <= 0 {
			continue
		}
		score *= 0.5 + 0.5*float64(len(matched))/float64(len(uniq)) // a file with every word beats one with half of them
		if phrase != "" && strings.Contains(d.body, phrase) {
			score *= 1.5
		}
		line, snip := semBestSnippet(d, uniq, phrase)
		h := semHit{Path: d.path, Line: line, Score: math.Round(score*10000) / 10000, Matched: matched, Exact: exact, Snippet: snip, FileLine: len(d.lines)}
		for _, s := range d.symbols {
			if line >= s.Start && line <= s.End {
				h.Symbol, h.Kind = s.Name, s.Kind
				break
			}
		}
		if h.Symbol == "" { // a comment line just above the function still belongs to it
			for _, s := range d.symbols {
				if s.Start > line && s.Start-line <= 3 {
					h.Symbol, h.Kind = s.Name, s.Kind
					break
				}
			}
		}
		hits = append(hits, h)
	}
	sort.Slice(hits, func(i, j int) bool {
		if len(idents) > 0 { // a file that holds the exact name outranks a file that mentions it
			ei, ej := len(hits[i].Exact) > 0, len(hits[j].Exact) > 0
			if ei != ej {
				return ei
			}
		}
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Path < hits[j].Path
	})
	return hits, uniq, ""
}

func (g *Gateway) projectDir(p string) string {
	return filepath.Join(g.P.Root, "projects", p)
}

// handleSemSearch: GET /api/semsearch?project=NAME&q=...&limit=10&path=src/
func (g *Gateway) handleSemSearch(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	q := r.URL.Query()
	project := q.Get("project")
	if project == "" {
		writeErr(w, 400, "حدد المشروع: project")
		return
	}
	if !g.okProject(w, project) {
		return
	}
	query := strings.TrimSpace(q.Get("q"))
	if query == "" {
		writeErr(w, 400, "اكتب اللي بتدور عليه: q")
		return
	}
	limit := 10
	if v, err := strconv.Atoi(q.Get("limit")); err == nil && v > 0 && v <= 50 {
		limit = v
	}
	dir := g.projectDir(project)
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		writeErr(w, 404, "المشروع مش موجود")
		return
	}
	docs, indexed, stale, auto, err := g.semLoadDocs(project, dir, q.Get("path"))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	hits, terms, note := semScore(docs, query)
	idents := semIdentifiers(docs, query)
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := semResponse{
		Project: project, Query: query, Terms: terms, Identifiers: idents, Results: hits,
		Files: len(docs), Indexed: indexed, Stale: stale, AutoIndexed: auto,
		Method: semSearchMethod, Note: note,
		Ms: time.Since(start).Milliseconds(),
	}
	if out.Results == nil {
		out.Results = []semHit{}
	}
	if len(docs) == 0 {
		out.Note = "المشروع مفيهوش ملفات نصية مفهرسة"
	}
	jsonOut(w, out)
}

// handleSemReindex: POST /api/semsearch/reindex {"project":"NAME"}
func (g *Gateway) handleSemReindex(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Project string `json:"project"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	if in.Project == "" {
		writeErr(w, 400, "حدد المشروع: project")
		return
	}
	if !g.okProject(w, in.Project) {
		return
	}
	dir := g.projectDir(in.Project)
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		writeErr(w, 404, "المشروع مش موجود")
		return
	}
	files, err := g.Mem.IndexProject(in.Project, dir)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	syms, _ := g.Mem.Symbols(in.Project, "")
	g.logDecision("search", "فهرسة المشروع "+in.Project, strconv.Itoa(files)+" ملف و"+strconv.Itoa(len(syms))+" رمز")
	jsonOut(w, map[string]any{"project": in.Project, "files": files, "symbols": len(syms), "ok": "الفهرس اتحدث"})
}

func (g *Gateway) registerStream4(mux *http.ServeMux) {
	g.regAPI(mux, "/api/semsearch", g.handleSemSearch)
	g.regAPI(mux, "/api/semsearch/reindex", g.handleSemReindex)
	g.registerSelfReview(mux)
}
