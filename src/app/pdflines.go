package app

// Reading order for our own Arabic PDFs. The writer draws one run at a time,
// right to left, and starts a new text object for each run, so the content stream
// has no line structure at all: the only thing that says two runs sit on the same
// line is their y coordinate from Td / Tm. This file groups the runs by that
// coordinate, puts each line's runs back into reading order, and reverses the
// letters inside each Arabic run. The result reads the way the page looks.

import (
	"bytes"
	"sort"
	"strconv"
	"strings"
)

// pdfDrawRun is one drawn piece of text, the baseline it sits on and where on
// that baseline it starts. The x matters for a line that mixes Arabic with
// numbers: the words have to be read from the right, the numbers from the left.
type pdfDrawRun struct {
	x    float64
	y    float64
	text string
}

// pdfDrawRuns walks a content stream and returns every drawn string with its baseline
// y, taken from the Td or Tm that positioned it.
func pdfDrawRuns(content []byte, uni map[uint16]string) []pdfDrawRun {
	var out []pdfDrawRun
	x, y := 0.0, 0.0
	s := content
	for i := 0; i < len(s); i++ {
		if s[i] == 'T' && i+1 < len(s) && (s[i+1] == 'd' || s[i+1] == 'm') {
			if v, ok := pdfBaselineY(s, i); ok {
				y = v
			}
			if v, ok := pdfBaselineX(s, i); ok {
				x = v
			}
			continue
		}
		if s[i] == '<' && i+1 < len(s) && s[i+1] != '<' {
			j := bytes.IndexByte(s[i:], '>')
			if j < 0 {
				break
			}
			h := string(s[i+1 : i+j])
			i += j
			window := s[i:]
			if len(window) > 24 {
				window = window[:24]
			}
			if bytes.Contains(window, []byte("Tj")) || bytes.Contains(window, []byte("TJ")) {
				if txt := pdfDecodeHexText(h, uni); txt != "" {
					out = append(out, pdfDrawRun{x: x, y: y, text: txt})
				}
			}
			continue
		}
		if s[i] != '(' {
			continue
		}
		var cur strings.Builder
		depth := 1
		i++
		for ; i < len(s) && depth > 0; i++ {
			c := s[i]
			switch c {
			case '\\':
				i++
				if i >= len(s) {
					break
				}
				switch s[i] {
				case 'n', 'r':
					cur.WriteByte('\n')
				case 't':
					cur.WriteByte('\t')
				default:
					cur.WriteByte(s[i])
				}
			case '(':
				depth++
				cur.WriteByte(c)
			case ')':
				depth--
				if depth > 0 {
					cur.WriteByte(c)
				}
			default:
				cur.WriteByte(c)
			}
		}
		window := s[i:]
		if len(window) > 24 {
			window = window[:24]
		}
		if bytes.Contains(window, []byte("Tj")) || bytes.Contains(window, []byte("TJ")) || bytes.Contains(window, []byte("'")) {
			out = append(out, pdfDrawRun{x: x, y: y, text: cur.String()})
		}
	}
	return out
}

// pdfBaselineY reads the baseline out of the operands in front of a Td or Tm at
// position end. Td takes x y, Tm takes a b c d e f, and y is the last-but-one for
// Td and the last for Tm. Both end with the y coordinate, so one reader serves
// both: the number immediately before the operator.
func pdfBaselineY(s []byte, end int) (float64, bool) {
	i := end - 1
	for i >= 0 && (s[i] == ' ' || s[i] == '\n' || s[i] == '\r' || s[i] == '\t') {
		i--
	}
	j := i
	for j >= 0 && (s[j] == '-' || s[j] == '+' || s[j] == '.' || (s[j] >= '0' && s[j] <= '9')) {
		j--
	}
	if j == i {
		return 0, false
	}
	v, err := strconv.ParseFloat(string(s[j+1:i+1]), 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// pdfLinesFromRuns turns runs into lines by their baseline and puts each line
// back into reading order. Within a line the drawn pieces are ordered by their x
// position, never by the order they appear in the stream, and then split into
// words: a line that is mostly Arabic is read right to left, so its words are
// reversed while each number keeps its own digits in order. That is what makes
// "التاريخ 03-12-2026 23:14" come out right instead of the drawn left to right
// sequence.
func pdfLinesFromRuns(runs []pdfDrawRun) []string {
	return pdfLinesFromRunsDir(runs, true)
}

// pdfLinesFromRunsVisual is the same for a document whose writer draws Arabic in
// visual order, which is what our own writer does.
func pdfLinesFromRunsVisual(runs []pdfDrawRun) []string {
	return pdfLinesFromRunsDir(runs, true)
}

// pdfLinesFromRunsPlain is for a document from another writer: the line is
// reversed only when its Arabic was drawn as shaped glyphs, because that is what
// says the order is visual.
func pdfLinesFromRunsPlain(runs []pdfDrawRun) []string {
	return pdfLinesFromRunsDir(runs, false)
}

func pdfLinesFromRunsDir(runs []pdfDrawRun, visual bool) []string {
	var lines []string
	for i := 0; i < len(runs); {
		j := i + 1
		for j < len(runs) && sameBaseline(runs[j].y, runs[i].y) {
			j++
		}
		group := append([]pdfDrawRun(nil), runs[i:j]...)
		sort.SliceStable(group, func(a, b int) bool { return group[a].x < group[b].x })
		lines = append(lines, pdfReadingLineDir(group, visual || hasArabicFormsIn(group)))
		i = j
	}
	// a single Latin letter alone on a line is a piece of the next line that a
	// writer positioned with its own transform: put it back where it belongs
	var merged []string
	for i := 0; i < len(lines); i++ {
		r := []rune(lines[i])
		if len(r) == 1 && ((r[0] >= 'A' && r[0] <= 'Z') || (r[0] >= 'a' && r[0] <= 'z')) && i+1 < len(lines) {
			lines[i+1] = lines[i] + lines[i+1]
			continue
		}
		merged = append(merged, lines[i])
	}
	return merged
}

// pdfToken is one word of a line with the direction a reader takes it in.
type pdfToken struct {
	text  string
	rtl   bool
	space bool // the drawn line had a gap before this word
}

// pdfReadingLine rebuilds one line in reading order from its drawn pieces.
func pdfReadingLine(group []pdfDrawRun) string {
	return pdfReadingLineDir(group, hasArabicFormsIn(group))
}

// hasArabicFormsIn reports whether any piece of the line was drawn as a shaped
// glyph, which is what says the run order is visual and has to be reversed.
func hasArabicFormsIn(group []pdfDrawRun) bool {
	for _, r := range group {
		if hasArabicForms(r.text) {
			return true
		}
	}
	return false
}

// pdfReadingLineDir rebuilds one line; reverseRTL says whether the Arabic runs
// were drawn in visual order and have to be reversed.
func pdfReadingLineDir(group []pdfDrawRun, reverseRTL bool) string {
	type piece struct {
		text  string
		space bool
	}
	var pieces []piece
	for i, r := range group {
		words := strings.Fields(r.text)
		lead := i > 0 && (len(r.text) > 0 && (r.text[0] == ' ' || strings.HasSuffix(group[i-1].text, " ")))
		for k, w := range words {
			pieces = append(pieces, piece{text: w, space: (k > 0) || (k == 0 && lead)})
		}
	}
	// A writer that draws one glyph per run leaves no space characters at all. The
	// x distance between runs then carries the word breaks: a gap much wider than
	// the usual advance between neighbouring runs is a space.
	if len(group) > 2 {
		var deltas []float64
		for i := 1; i < len(group); i++ {
			if d := group[i].x - group[i-1].x; d > 0 {
				deltas = append(deltas, d)
			}
		}
		if len(deltas) > 1 {
			sort.Float64s(deltas)
			med := deltas[len(deltas)/2]
			if med > 0 {
				pi := 0
				for i, r := range group {
					n := len(strings.Fields(r.text))
					if i > 0 && group[i].x-group[i-1].x > med*1.8 && pi < len(pieces) {
						pieces[pi].space = true
					}
					pi += n
				}
			}
		}
	}
	var tokens []pdfToken
	rtlCount, ltrCount := 0, 0
	for _, pc := range pieces {
		t := pdfToken{text: pc.text, rtl: hasArabicRune(pc.text), space: pc.space}
		if t.rtl {
			if reverseRTL {
				t.text = pdfReverseArabic(t.text)
			}
			t.text = pdfNormalizeArabic(t.text)
			rtlCount++
		} else if hasLatinOrDigit(pc.text) {
			ltrCount++
		}
		tokens = append(tokens, t)
	}
	if rtlCount == 0 {
		return pdfJoinTokens(tokens)
	}
	// An Arabic line reads right to left. The rightmost drawn word says which way
	// the line runs: when it is Arabic the whole line is reversed, so numbers keep
	// their digits but the words land in reading order.
	if reverseRTL && (tokens[len(tokens)-1].rtl || rtlCount >= ltrCount) {
		// the gaps belong to the space between two words, so reversing the words
		// moves each gap to the other side of the pair
		gaps := make([]bool, len(tokens))
		for i, t := range tokens {
			gaps[i] = t.space
		}
		n := len(tokens)
		for a, b := 0, n-1; a < b; a, b = a+1, b-1 {
			tokens[a], tokens[b] = tokens[b], tokens[a]
		}
		for i := 1; i < n; i++ {
			tokens[i].space = gaps[n-i]
		}
		tokens[0].space = false
	}
	return pdfJoinTokens(tokens)
}

// pdfJoinTokens puts the words back together with the spaces the stream does not
// carry: one space between words, none before punctuation.
func pdfJoinTokens(tokens []pdfToken) string {
	var b strings.Builder
	attach := func(w string) bool {
		return w == ":" || w == "," || w == "." || w == ")" || w == ";" || w == "!" || w == "?"
	}
	for i, t := range tokens {
		if i > 0 && (t.space || t.rtl != tokens[i-1].rtl) && !attach(t.text) && !strings.HasPrefix(t.text, "(") {
			b.WriteByte(' ')
		}
		b.WriteString(t.text)
	}
	return b.String()
}

// hasArabicRune reports whether the text carries Arabic letters, in either the
// typed or the drawn form.
func hasArabicRune(s string) bool {
	for _, r := range s {
		if pdfIsArabicRune(r) || (r >= 0xFE70 && r <= 0xFEFC) {
			return true
		}
	}
	return false
}

// hasLatinOrDigit reports whether a word is one a reader scans left to right.
func hasLatinOrDigit(s string) bool {
	for _, r := range s {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return true
		}
	}
	return false
}

// pdfBaselineX reads the x of a Td or Tm at position end: the first operand for
// Td, the fifth for Tm.
func pdfBaselineX(s []byte, end int) (float64, bool) {
	start := end
	for start > 0 && s[start-1] != '\n' && s[start-1] != '\r' {
		start--
	}
	fields := strings.Fields(string(s[start:end]))
	op := ""
	if len(fields) > 0 {
		op = fields[len(fields)-1]
	}
	switch {
	case strings.HasSuffix(op, "Td") || strings.HasSuffix(op, "TD"):
		nums := fields[:len(fields)-1]
		if len(nums) >= 2 {
			if v, err := strconv.ParseFloat(nums[len(nums)-2], 64); err == nil {
				return v, true
			}
		}
	case strings.HasSuffix(op, "Tm"):
		nums := fields[:len(fields)-1]
		if len(nums) >= 6 {
			if v, err := strconv.ParseFloat(nums[4], 64); err == nil {
				return v, true
			}
		}
	}
	return 0, false
}

// pdfNeedsSpace reports whether a space belongs between what has been written and
// the next drawn run: the stream carries no space of its own, so two words that
// were drawn separately would otherwise run together.
func pdfNeedsSpace(written, next string) bool {
	if written == "" || next == "" {
		return false
	}
	w := []rune(written)
	last := w[len(w)-1]
	first := []rune(next)[0]
	wordy := func(r rune) bool {
		return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || pdfIsArabicRune(r)
	}
	if !wordy(last) || !wordy(first) {
		return false
	}
	return true
}

// sameBaseline reports whether two y coordinates belong to the same line. A
// fraction of a point is noise from rounding, not a new line.
func sameBaseline(a, b float64) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 1.2
}
