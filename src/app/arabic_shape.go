package app

// Arabic shaping and bidi ordering, written here so a PDF (or anything else we
// draw ourselves) shows real joined Arabic instead of isolated letters. Nothing
// external is used: the presentation forms come from the Unicode block
// Arabic Presentation Forms-B, which the embedded font maps completely.

import "strings"

// arabicForms lists, per base letter, the four contextual forms:
// isolated, final, initial, medial. A zero means that form does not exist
// (a right-joining letter has no initial or medial form).
var arabicForms = map[rune][4]rune{
	'ء': {0xFE80, 0, 0, 0},
	'آ': {0xFE81, 0xFE82, 0, 0},
	'أ': {0xFE83, 0xFE84, 0, 0},
	'ؤ': {0xFE85, 0xFE86, 0, 0},
	'إ': {0xFE87, 0xFE88, 0, 0},
	'ئ': {0xFE89, 0xFE8A, 0xFE8B, 0xFE8C},
	'ا': {0xFE8D, 0xFE8E, 0, 0},
	'ب': {0xFE8F, 0xFE90, 0xFE91, 0xFE92},
	'ة': {0xFE93, 0xFE94, 0, 0},
	'ت': {0xFE95, 0xFE96, 0xFE97, 0xFE98},
	'ث': {0xFE99, 0xFE9A, 0xFE9B, 0xFE9C},
	'ج': {0xFE9D, 0xFE9E, 0xFE9F, 0xFEA0},
	'ح': {0xFEA1, 0xFEA2, 0xFEA3, 0xFEA4},
	'خ': {0xFEA5, 0xFEA6, 0xFEA7, 0xFEA8},
	'د': {0xFEA9, 0xFEAA, 0, 0},
	'ذ': {0xFEAB, 0xFEAC, 0, 0},
	'ر': {0xFEAD, 0xFEAE, 0, 0},
	'ز': {0xFEAF, 0xFEB0, 0, 0},
	'س': {0xFEB1, 0xFEB2, 0xFEB3, 0xFEB4},
	'ش': {0xFEB5, 0xFEB6, 0xFEB7, 0xFEB8},
	'ص': {0xFEB9, 0xFEBA, 0xFEBB, 0xFEBC},
	'ض': {0xFEBD, 0xFEBE, 0xFEBF, 0xFEC0},
	'ط': {0xFEC1, 0xFEC2, 0xFEC3, 0xFEC4},
	'ظ': {0xFEC5, 0xFEC6, 0xFEC7, 0xFEC8},
	'ع': {0xFEC9, 0xFECA, 0xFECB, 0xFECC},
	'غ': {0xFECD, 0xFECE, 0xFECF, 0xFED0},
	'ف': {0xFED1, 0xFED2, 0xFED3, 0xFED4},
	'ق': {0xFED5, 0xFED6, 0xFED7, 0xFED8},
	'ك': {0xFED9, 0xFEDA, 0xFEDB, 0xFEDC},
	'ل': {0xFEDD, 0xFEDE, 0xFEDF, 0xFEE0},
	'م': {0xFEE1, 0xFEE2, 0xFEE3, 0xFEE4},
	'ن': {0xFEE5, 0xFEE6, 0xFEE7, 0xFEE8},
	'ه': {0xFEE9, 0xFEEA, 0xFEEB, 0xFEEC},
	'و': {0xFEED, 0xFEEE, 0, 0},
	'ى': {0xFEEF, 0xFEF0, 0, 0},
	'ي': {0xFEF1, 0xFEF2, 0xFEF3, 0xFEF4},
}

// lamAlef maps lam + alef-family to its two forms (isolated, final).
var lamAlef = map[rune][2]rune{
	'آ': {0xFEF5, 0xFEF6},
	'أ': {0xFEF7, 0xFEF8},
	'إ': {0xFEF9, 0xFEFA},
	'ا': {0xFEFB, 0xFEFC},
}

// joinsForward reports whether the letter can connect to the letter after it.
func joinsForward(r rune) bool {
	f, ok := arabicForms[r]
	return ok && f[2] != 0
}

// joinsBackward reports whether the letter can connect to the letter before it.
func joinsBackward(r rune) bool {
	f, ok := arabicForms[r]
	return ok && f[1] != 0
}

// isArabicLetter reports whether r is one of the letters we shape.
func isArabicLetter(r rune) bool {
	_, ok := arabicForms[r]
	return ok
}

// shapeArabic turns a logical-order Arabic string into presentation forms with
// the right contextual shape for each letter, including the lam-alef ligature.
// Non-Arabic characters pass through unchanged, and they break the join.
func shapeArabic(s string) string {
	rs := []rune(s)
	out := make([]rune, 0, len(rs))
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if r == 'ل' && i+1 < len(rs) {
			if f, ok := lamAlef[rs[i+1]]; ok {
				// the ligature takes the final form when something joins before it
				form := f[0]
				if i > 0 && joinsForward(rs[i-1]) {
					form = f[1]
				}
				out = append(out, form)
				i++ // the alef is part of the ligature
				continue
			}
		}
		forms, ok := arabicForms[r]
		if !ok {
			out = append(out, r)
			continue
		}
		prevJoins := i > 0 && joinsForward(rs[i-1])
		nextJoins := i+1 < len(rs) && joinsBackward(rs[i+1])
		var form rune
		switch {
		case prevJoins && nextJoins && forms[3] != 0:
			form = forms[3] // medial
		case prevJoins && forms[1] != 0:
			form = forms[1] // final
		case nextJoins && forms[2] != 0:
			form = forms[2] // initial
		default:
			form = forms[0] // isolated
		}
		out = append(out, form)
	}
	return string(out)
}

// rtlRune reports whether r belongs to a right-to-left run.
func rtlRune(r rune) bool {
	switch {
	case r >= 0x0600 && r <= 0x06FF, r >= 0x0750 && r <= 0x077F, r >= 0xFB50 && r <= 0xFDFF, r >= 0xFE70 && r <= 0xFEFF:
		return true
	}
	return false
}

// neutralRune is punctuation and space: it takes the direction of its neighbours.
func neutralRune(r rune) bool {
	switch r {
	case ' ', '\t', '.', ',', ':', ';', '!', '?', '-', '(', ')', '[', ']', '"', '\'', '/', '،', '؛', '؟', '«', '»', '…':
		return true
	}
	return false
}

// bidiOrder puts one already shaped line into visual order for an RTL paragraph:
// RTL runs are reversed, and a run of digits or Latin letters stays in its own
// order inside the line. This is the simple two-direction algorithm a text line
// needs; it is not a full UBA implementation.
func bidiOrder(s string) string {
	type seg struct {
		rtl   bool
		neu   bool // a run of spaces/punctuation: never reversed, only placed
		runes []rune
	}
	var segs []seg
	for _, r := range s {
		if len(segs) > 0 {
			last := &segs[len(segs)-1]
			if neutralRune(r) {
				if last.neu {
					last.runes = append(last.runes, r)
					continue
				}
				segs = append(segs, seg{rtl: true, neu: true, runes: []rune{r}})
				continue
			}
			if !last.neu && rtlRune(r) == last.rtl {
				last.runes = append(last.runes, r)
				continue
			}
		}
		segs = append(segs, seg{rtl: rtlRune(r), runes: []rune{r}})
	}
	// an RTL paragraph: the runs come out in reverse order, RTL letter runs are
	// reversed inside, and neutral runs keep their own characters as they are
	var b strings.Builder
	for i := len(segs) - 1; i >= 0; i-- {
		if segs[i].rtl && !segs[i].neu {
			for j := len(segs[i].runes) - 1; j >= 0; j-- {
				b.WriteRune(segs[i].runes[j])
			}
		} else {
			b.WriteString(string(segs[i].runes))
		}
	}
	return b.String()
}

// shapeLine shapes and then orders one line for drawing.
func shapeLine(s string) string { return bidiOrder(shapeArabic(s)) }
