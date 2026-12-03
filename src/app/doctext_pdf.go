package app

// PDF text extraction for doctext, standard library only. It reads the content
// streams, undoes the filters a PDF uses (FlateDecode and ASCII85Decode), and
// pulls the text out of the Tj / TJ operators, both the literal (text) form and
// the hex <0003> form that Arabic and other CID fonts use. Hex codes are mapped
// back to letters through the document's own ToUnicode CMaps, which is how Arabic
// comes out as Arabic instead of glyph numbers. Embedded font programs and images
// are skipped: their bytes are not text and used to leak into the output as
// garbage. It does NOT do OCR: a scanned PDF has no text and says so plainly, and
// an encrypted PDF is refused instead of guessed at.

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
)

// pdfRunSep marks where one drawn text run ends inside a page's extracted text.
// It only appears in documents our own writer produced, where the run order
// carries meaning and has to be put back.
const pdfRunSep = 0x1f

// pdfStream is one stream payload with the dictionary text that describes it.
type pdfStream struct {
	data []byte
	dict []byte
}

// pdfStreams returns every stream payload, decoded when it carries a filter we
// understand.
func pdfStreams(b []byte) []pdfStream {
	var out []pdfStream
	for {
		i := bytes.Index(b, []byte("stream"))
		if i < 0 {
			break
		}
		j := i + len("stream")
		if j < len(b) && b[j] == '\r' {
			j++
		}
		if j < len(b) && b[j] == '\n' {
			j++
		}
		k := bytes.Index(b[j:], []byte("endstream"))
		if k < 0 {
			break
		}
		payload := b[j : j+k]
		head := b[:i]
		if len(head) > 400 {
			head = head[len(head)-400:]
		}
		b = b[j+k+len("endstream"):]
		if pdfFontOrImage(head) { // a font program or an image is bytes, not text
			continue
		}
		data := payload
		if bytes.Contains(head, []byte("/ASCII85Decode")) {
			dec, derr := pdfASCII85(data)
			if derr != nil {
				continue
			}
			data = dec
		}
		if bytes.Contains(head, []byte("/FlateDecode")) {
			zr, err := zlib.NewReader(bytes.NewReader(data))
			if err != nil {
				continue
			}
			raw, rerr := io.ReadAll(io.LimitReader(zr, docTextMaxBytes))
			zr.Close()
			if rerr != nil {
				continue
			}
			data = raw
		}
		out = append(out, pdfStream{data: data, dict: head})
	}
	return out
}

// pdfFontOrImage reports whether a stream dictionary describes a font program or
// an image, whose bytes must never be read as text.
func pdfFontOrImage(head []byte) bool {
	for _, k := range [][]byte{[]byte("/FontFile"), []byte("/Subtype /Image"), []byte("/Subtype/Image"), []byte("/Length1")} {
		if bytes.Contains(head, k) {
			return true
		}
	}
	return false
}

// pdfASCII85 decodes an ASCII85 payload, the filter some PDF writers use to keep
// a stream to printable characters.
func pdfASCII85(b []byte) ([]byte, error) {
	var out []byte
	var grp [5]byte
	n := 0
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch {
		case c == '~':
			if i+1 < len(b) && b[i+1] == '>' {
				i = len(b)
			}
		case c == 'z' && n == 0:
			out = append(out, 0, 0, 0, 0)
		case c == ' ' || c == '\n' || c == '\r' || c == '\t':
			continue
		case c < '!' || c > 'u':
			return nil, errors.New("ascii85: bad character")
		default:
			grp[n] = c - '!'
			n++
			if n == 5 {
				var v uint32
				for _, d := range grp {
					v = v*85 + uint32(d)
				}
				out = append(out, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
				n = 0
			}
		}
	}
	if n > 0 { // a short final group pads with 'u'
		for k := n; k < 5; k++ {
			grp[k] = 84
		}
		var v uint32
		for _, d := range grp {
			v = v*85 + uint32(d)
		}
		full := []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
		out = append(out, full[:n-1]...)
	}
	return out, nil
}

// pdfUnicodeMap reads every ToUnicode CMap in the document and returns the map
// from a character code to the text it stands for. Without this an Arabic PDF is
// a list of glyph numbers.
func pdfUnicodeMap(streams []pdfStream) map[uint16]string {
	m := map[uint16]string{}
	for _, s := range streams {
		if !bytes.Contains(s.data, []byte("beginbfchar")) && !bytes.Contains(s.data, []byte("beginbfrange")) {
			continue
		}
		pdfParseCMap(s.data, m)
	}
	return m
}

// pdfParseCMap fills m from the bfchar and bfrange sections of one CMap.
func pdfParseCMap(b []byte, m map[uint16]string) {
	txt := string(b)
	for _, sect := range []struct{ begin, end string }{
		{"beginbfchar", "endbfchar"},
		{"beginbfrange", "endbfrange"},
	} {
		at := 0
		for {
			i := strings.Index(txt[at:], sect.begin)
			if i < 0 {
				break
			}
			start := at + i + len(sect.begin)
			end := strings.Index(txt[start:], sect.end)
			if end < 0 {
				break
			}
			body := txt[start : start+end]
			at = start + end
			for _, line := range strings.Split(body, "\n") {
				pdfCMapLine(line, m)
			}
		}
	}
}

// pdfCMapLine reads one line of a CMap section: either "lo hi dest" for a range
// or "code dest" for a single character.
func pdfCMapLine(line string, m map[uint16]string) {
	fields := strings.Fields(strings.TrimSpace(line))
	var hexes []string
	for _, f := range fields {
		if strings.HasPrefix(f, "<") {
			hexes = append(hexes, strings.Trim(f, "<>"))
		} else if strings.HasPrefix(f, "[") { // an array of destinations follows
			for _, g := range fields {
				if strings.HasPrefix(g, "<") && len(hexes) >= 2 {
					hexes = append(hexes, strings.Trim(g, "<>"))
				}
			}
		}
	}
	if len(hexes) < 2 {
		return
	}
	lo, ok := pdfHexUint(hexes[0])
	if !ok {
		return
	}
	if len(hexes) == 2 { // single character
		if s, ok := pdfHexString(hexes[1]); ok {
			m[uint16(lo)] = s
		}
		return
	}
	hi, ok := pdfHexUint(hexes[1])
	if !ok || hi < lo || hi-lo > 4096 {
		return
	}
	if len(hexes) == 3 { // "<lo> <hi> <destStart>": destStart counts up with the code
		start, ok := pdfHexUint(hexes[2])
		if !ok {
			return
		}
		for code := lo; code <= hi; code++ {
			m[uint16(code)] = string(rune(start + (code - lo)))
		}
		return
	}
	for k, dest := range hexes[2:] { // "<lo> <hi> [<d1> <d2> ...]"
		code := lo + uint32(k)
		if code > hi {
			break
		}
		if s, ok := pdfHexString(dest); ok {
			m[uint16(code)] = s
		}
	}
}

func pdfHexUint(h string) (uint32, bool) {
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return 0, false
	}
	return uint32(v), true
}

// pdfHexString turns a hex destination into text: one rune per 2-byte unit, or a
// UTF-16 pair when the value is above the basic plane.
func pdfHexString(h string) (string, bool) {
	raw, err := hex.DecodeString(h)
	if err != nil || len(raw) == 0 {
		return "", false
	}
	var b strings.Builder
	for i := 0; i+1 < len(raw); i += 2 {
		v := uint16(raw[i])<<8 | uint16(raw[i+1])
		if v >= 0xD800 && v <= 0xDBFF && i+3 < len(raw) {
			lo := uint16(raw[i+2])<<8 | uint16(raw[i+3])
			if lo >= 0xDC00 && lo <= 0xDFFF {
				b.WriteRune(rune(0x10000 + (uint32(v-0xD800) << 10) + uint32(lo-0xDC00)))
				i += 2
				continue
			}
		}
		b.WriteRune(rune(v))
	}
	if b.Len() == 0 && len(raw) == 1 {
		b.WriteRune(rune(raw[0]))
	}
	return b.String(), true
}

// pdfStrings pulls the visible text out of one decoded content stream. Literal
// (text) strings are read as they are, hex <...> strings are looked up in the
// document's ToUnicode map.
func pdfStrings(content []byte, uni map[uint16]string, visual bool) string {
	var b strings.Builder
	s := content
	for i := 0; i < len(s); i++ {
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
			if !bytes.Contains(window, []byte("Tj")) && !bytes.Contains(window, []byte("TJ")) {
				continue
			}
			if txt := pdfDecodeHexText(h, uni); txt != "" {
				b.WriteString(txt)
			}
			if visual {
				b.WriteByte(pdfRunSep)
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
			b.WriteString(cur.String())
			if visual {
				b.WriteByte(pdfRunSep)
			}
		}

	}
	return b.String()
}

// pdfDecodeHexText turns one hex string into text through the ToUnicode map. With
// no map to go on it falls back to reading the bytes as Latin letters, which is
// what a simple font means.
func pdfDecodeHexText(h string, uni map[uint16]string) string {
	h = strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, h)
	raw, err := hex.DecodeString(h)
	if err != nil || len(raw) == 0 {
		return ""
	}
	if len(uni) > 0 && len(raw)%2 == 0 {
		var b strings.Builder
		miss := 0
		for i := 0; i+1 < len(raw); i += 2 {
			code := uint16(raw[i])<<8 | uint16(raw[i+1])
			if s, ok := uni[code]; ok {
				b.WriteString(s)
			} else {
				miss++
			}
		}
		if b.Len() > 0 {
			return b.String()
		}
		if miss == 0 {
			return ""
		}
	}
	var b strings.Builder
	for _, c := range raw {
		if c >= 32 || c == '\n' || c == '\t' {
			b.WriteRune(rune(c))
		}
	}
	return b.String()
}

// pdfArabicForms maps the Arabic presentation forms (U+FE70..U+FEFC), the shapes
// a PDF font draws, back to the base letters a reader types and searches for.
var pdfArabicForms = func() map[rune]rune {
	m := map[rune]rune{0xFE70: 0x0621, 0xFE71: 0x0621, 0xFE72: 0x0621, 0xFE74: 0x0621, 0xFE76: 0x0621, 0xFE77: 0x0621, 0xFE78: 0x0621, 0xFE79: 0x0621, 0xFE7A: 0x0621, 0xFE7B: 0x0621, 0xFE7C: 0x0621, 0xFE7D: 0x0621, 0xFE7E: 0x0621, 0xFE7F: 0x0621}
	// each letter below has up to four shapes: isolated, final, initial, medial
	letters := []struct {
		base rune
		form rune // first presentation form of this letter
		n    int
	}{
		{0x0622, 0xFE81, 2}, {0x0623, 0xFE83, 2}, {0x0624, 0xFE85, 2}, {0x0625, 0xFE87, 2},
		{0x0626, 0xFE89, 4}, {0x0627, 0xFE8D, 2}, {0x0628, 0xFE8F, 4}, {0x0629, 0xFE93, 2},
		{0x062A, 0xFE95, 4}, {0x062B, 0xFE99, 4}, {0x062C, 0xFE9D, 4}, {0x062D, 0xFEA1, 4},
		{0x062E, 0xFEA5, 4}, {0x062F, 0xFEA9, 2}, {0x0630, 0xFEAB, 2}, {0x0631, 0xFEAD, 2},
		{0x0632, 0xFEAF, 2}, {0x0633, 0xFEB1, 4}, {0x0634, 0xFEB5, 4}, {0x0635, 0xFEB9, 4},
		{0x0636, 0xFEBD, 4}, {0x0637, 0xFEC1, 4}, {0x0638, 0xFEC5, 4}, {0x0639, 0xFEC9, 4},
		{0x063A, 0xFECD, 4}, {0x0641, 0xFED1, 4}, {0x0642, 0xFED5, 4}, {0x0643, 0xFED9, 4},
		{0x0644, 0xFEDD, 4}, {0x0645, 0xFEE1, 4}, {0x0646, 0xFEE5, 4}, {0x0647, 0xFEE9, 4},
		{0x0648, 0xFEED, 2}, {0x0649, 0xFEEF, 2}, {0x064A, 0xFEF1, 4},
	}
	for _, l := range letters {
		for i := 0; i < l.n; i++ {
			m[l.form+rune(i)] = l.base
		}
	}
	// lam-alef ligatures
	for i, base := range []rune{0x0622, 0x0623, 0x0625, 0x0627} {
		m[0xFEF5+rune(2*i)] = base
		m[0xFEF6+rune(2*i)] = base
	}
	return m
}()

// hasArabicForms reports whether the text carries drawn Arabic shapes rather than
// typed letters, which is what tells us the run order is visual.
func hasArabicForms(s string) bool {
	for _, r := range s {
		if r >= 0xFE70 && r <= 0xFEFC {
			return true
		}
	}
	return false
}

// pdfNormalizeArabic turns drawn shapes into the letters they stand for, so
// "ﺎﻟﻔﺎﺗﻮرة" reads and searches as "الفاتورة".
func pdfNormalizeArabic(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return r >= 0xFE70 && r <= 0xFEFF }) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if r >= 0xFEF5 && r <= 0xFEFC { // lam-alef ligature: two letters, not one
			b.WriteString("لا")
			continue
		}
		if base, ok := pdfArabicForms[r]; ok {
			b.WriteRune(base)
			continue
		}
		if r >= 0xFE70 && r <= 0xFEFF { // an unmapped shape: drop the bidi marks, keep the rest
			if r >= 0xFEFF {
				continue
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}

// pdfFixArabicOrder repairs the one thing a reader cannot guess: our own PDF
// writer draws Arabic the way it looks, right to left, so the glyphs come out of
// the content stream in visual order. Reversing each run of Arabic letters puts
// them back into the order a reader types and searches for. It is applied only to
// documents that embed our font, so a PDF from another writer is left alone.
func pdfFixArabicOrder(text string) string {
	text = strings.ReplaceAll(text, string(rune(pdfRunSep)), "")
	lines := strings.Split(text, "\n")
	for li, line := range lines {
		lines[li] = pdfReverseArabic(line)
	}
	return strings.Join(lines, "\n")
}

// pdfReverseArabic reverses each run of Arabic letters inside one drawn run,
// because the writer emits them in visual order.
func pdfReverseArabic(run string) string {
	rs := []rune(run)
	for i := 0; i < len(rs); i++ {
		if !pdfIsArabicRune(rs[i]) {
			continue
		}
		j := i
		for j < len(rs) && pdfIsArabicRune(rs[j]) {
			j++
		}
		for a, b := i, j-1; a < b; a, b = a+1, b-1 {
			rs[a], rs[b] = rs[b], rs[a]
		}
		i = j
	}
	return string(rs)
}

// pdfIsArabicRune reports whether a rune is an Arabic letter that our writer
// draws in visual order.
func pdfIsArabicRune(r rune) bool {
	return r >= 0x0620 && r <= 0x064A || r >= 0x0660 && r <= 0x06FF || r >= 0xFE70 && r <= 0xFEFF
}

// pdfTextFromFile is the entry point used by doctext.
func pdfTextFromFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", errors.New("الملف مش موجود")
	}
	if len(b) > docTextMaxBytes {
		return "", errors.New("الملف كبير أكتر من 8 ميجا، قسّمه الأول")
	}
	if bytes.Contains(b, []byte("/Encrypt")) {
		return "", errors.New("PDF مشفّر، مش هحاول أخمّن محتواه. شيل التشفير الأول")
	}
	streams := pdfStreams(b)
	uni := pdfUnicodeMap(streams)
	visual := bytes.Contains(b, []byte("/ZaynoxArabic")) // our own writer draws Arabic in visual order
	var parts []string
	for _, st := range streams {
		if bytes.Contains(st.data, []byte("beginbfchar")) || bytes.Contains(st.data, []byte("beginbfrange")) {
			continue // the CMap itself is not page text
		}
		if visual {
			// our own writer has no line structure in the stream, so the lines are
			// rebuilt from the baseline of every drawn run
			if t := strings.TrimSpace(strings.Join(pdfLinesFromRunsVisual(pdfDrawRuns(st.data, uni)), "\n")); t != "" {
				parts = append(parts, t)
			}
			continue
		}
		if !visual {
			// another writer also positions every run, so the same builder puts its
			// lines and words in reading order
			if t := strings.TrimSpace(strings.Join(pdfLinesFromRunsPlain(pdfDrawRuns(st.data, uni)), "\n")); t != "" {
				parts = append(parts, t)
			}
			continue
		}
		if t := pdfStrings(st.data, uni, visual); strings.TrimSpace(t) != "" {
			// A writer that draws shaped Arabic glyphs (the presentation forms) is
			// drawing them in visual order, right to left, so each Arabic run is
			// reversed back into reading order and the shapes become base letters.
			// A writer that stores base letters already stores reading order, and is
			// left alone.
			if hasArabicForms(t) {
				t = pdfNormalizeArabic(pdfReverseArabic(t))
			} else {
				t = pdfNormalizeArabic(t)
			}
			parts = append(parts, t)
		}
	}
	text := tidyDocText(strings.Join(parts, "\n"))
	if text == "" {
		return "", errors.New("مفيش نص مقروء في الـPDF. غالبًا ده ملف ممسوح (صور) ومحتاج OCR، وده مش موجود هنا")
	}
	return text, nil
}
