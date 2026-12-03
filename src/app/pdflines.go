package app

// Reading order for our own Arabic PDFs. The writer draws one run at a time,
// right to left, and starts a new text object for each run, so the content stream
// has no line structure at all: the only thing that says two runs sit on the same
// line is their y coordinate from Td / Tm. This file groups the runs by that
// coordinate, puts each line's runs back into reading order, and reverses the
// letters inside each Arabic run. The result reads the way the page looks.

import (
	"bytes"
	"strconv"
	"strings"
)

// pdfDrawRun is one drawn piece of text and the baseline it sits on.
type pdfDrawRun struct {
	y    float64
	text string
}

// pdfDrawRuns walks a content stream and returns every drawn string with its baseline
// y, taken from the Td or Tm that positioned it.
func pdfDrawRuns(content []byte, uni map[uint16]string) []pdfDrawRun {
	var out []pdfDrawRun
	y := 0.0
	s := content
	for i := 0; i < len(s); i++ {
		if s[i] == 'T' && i+1 < len(s) && (s[i+1] == 'd' || s[i+1] == 'm') {
			if v, ok := pdfBaselineY(s, i); ok {
				y = v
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
					out = append(out, pdfDrawRun{y: y, text: txt})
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
			out = append(out, pdfDrawRun{y: y, text: cur.String()})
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

// pdfLinesFromRuns turns runs into lines by their baseline, puts each line back
// into reading order, and fixes the letters inside every Arabic run.
func pdfLinesFromRuns(runs []pdfDrawRun) []string {
	var lines []string
	for i := 0; i < len(runs); {
		j := i + 1
		for j < len(runs) && sameBaseline(runs[j].y, runs[i].y) {
			j++
		}
		group := append([]pdfDrawRun(nil), runs[i:j]...)
		// the runs were drawn right to left, so their order inside the line is reversed
		for a, b := 0, len(group)-1; a < b; a, b = a+1, b-1 {
			group[a], group[b] = group[b], group[a]
		}
		var line strings.Builder
		for _, r := range group {
			piece := pdfReverseArabic(r.text)
			// the space between two drawn runs is not in the stream: put it back
			// when both sides end and start with a letter or a digit
			if line.Len() > 0 && pdfNeedsSpace(line.String(), piece) {
				line.WriteByte(' ')
			}
			line.WriteString(piece)
		}
		lines = append(lines, line.String())
		i = j
	}
	return lines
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
	return d < 0.75
}
