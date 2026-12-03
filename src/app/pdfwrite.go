package app

// A small PDF writer that puts real Arabic on the page: the text is shaped and
// ordered by arabic_shape.go, the glyphs come from the embedded Noto Naskh, and
// the font is embedded (FontFile2) so the file opens the same on any machine.
// Everything here is ours: no PDF library, no external tool.

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	pdfPageW   = 595.0 // A4 at 72 dpi
	pdfPageH   = 842.0
	pdfMargin  = 48.0
	pdfLineH   = 20.0
	pdfFontPt  = 13.0
	pdfTitlePt = 18.0
)

// pdfRun is one script run inside a line: Arabic runs are drawn with the
// embedded font and their glyph ids, Latin/digit runs with Helvetica (the
// embedded Arabic font has no Latin letters at all, so they must not vanish).
type pdfRun struct {
	arabic bool
	gids   []uint16
	text   string
	width  float64
}

// pdfLine is one drawn line: its runs and the total width in points.
type pdfLine struct {
	runs  []pdfRun
	width float64
}

// isArabicForm reports whether a shaped rune belongs to the Arabic font.
func isArabicForm(r rune) bool {
	return (r >= 0x0600 && r <= 0x06FF) || (r >= 0xFB50 && r <= 0xFDFF) || (r >= 0xFE70 && r <= 0xFEFF)
}

// helvWidth is the Helvetica advance for one character in 1000-unit space.
func helvWidth(r rune) float64 {
	switch {
	case r == ' ':
		return 278
	case r >= '0' && r <= '9':
		return 556
	case r >= 'A' && r <= 'Z':
		return 667
	case r >= 'a' && r <= 'z':
		return 556
	case r == '.' || r == ',' || r == ':' || r == ';' || r == '\'' || r == '!':
		return 278
	case r == '(' || r == ')' || r == '[' || r == ']':
		return 333
	case r == '/' || r == '-':
		return 333
	}
	return 556
}

// pdfEsc escapes a latin run for a PDF literal string.
func pdfEsc(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '(', ')', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			if r < 32 || r > 126 {
				b.WriteByte('?')
				continue
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

// baseFormOf maps a presentation form back to the base letter(s) it came from,
// so the PDF's ToUnicode map gives real letters when the text is copied out.
func baseFormOf(r rune) string {
	if s, ok := pdfBaseCache[r]; ok {
		return s
	}
	return string(r)
}

var pdfBaseCache = func() map[rune]string {
	m := map[rune]string{}
	for base, forms := range arabicForms {
		for _, f := range forms {
			if f != 0 {
				m[f] = string(base)
			}
		}
	}
	for alef, lig := range lamAlef {
		m[lig[0]] = "ل" + string(alef)
		m[lig[1]] = "ل" + string(alef)
	}
	return m
}()

// pdfToUnicode builds the ToUnicode CMap for the glyphs we drew: copying text out
// of the PDF then gives the real Arabic letters instead of glyph codes.
func pdfToUnicode(gidBase map[uint16]string) []byte {
	var ids []uint16
	for g := range gidBase {
		ids = append(ids, g)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	var b bytes.Buffer
	b.WriteString("/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n")
	b.WriteString("/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n")
	b.WriteString("/CMapName /Adobe-Identity-UCS def\n/CMapType 2 def\n")
	b.WriteString("1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n")
	for start := 0; start < len(ids); start += 100 {
		end := start + 100
		if end > len(ids) {
			end = len(ids)
		}
		fmt.Fprintf(&b, "%d beginbfchar\n", end-start)
		for _, g := range ids[start:end] {
			var dst strings.Builder
			for _, r := range gidBase[g] {
				if r > 0xFFFF {
					continue
				}
				fmt.Fprintf(&dst, "%04X", r)
			}
			fmt.Fprintf(&b, "<%04X> <%s>\n", g, dst.String())
		}
		b.WriteString("endbfchar\n")
	}
	b.WriteString("endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend\n")
	return b.Bytes()
}

// pdfEncodeLine turns logical-order text into script runs plus the width in points.
func pdfEncodeLine(cmap *fontCMap, gl *fontGlyphs, s string, size float64) pdfLine {
	return pdfEncodeLineInto(cmap, gl, s, size, nil)
}

// pdfEncodeLineInto is pdfEncodeLine that also records which base letters each
// glyph stands for, for the ToUnicode map.
func pdfEncodeLineInto(cmap *fontCMap, gl *fontGlyphs, s string, size float64, gidBase map[uint16]string) pdfLine {
	vis := shapeLine(s)
	var ln pdfLine
	for _, r := range vis {
		if r == ' ' { // a space belongs to the run it sits in, so latin words keep their spacing
			if len(ln.runs) == 0 {
				ln.runs = append(ln.runs, pdfRun{arabic: true})
			}
			run := &ln.runs[len(ln.runs)-1]
			if run.arabic {
				if gid, err := cmap.glyph(r); err == nil {
					run.gids = append(run.gids, gid)
					run.width += float64(gl.advance(gid)) * size / 1000
					if gidBase != nil {
						if _, seen := gidBase[gid]; !seen {
							gidBase[gid] = baseFormOf(r)
						}
					}
				}
			} else {
				run.text += " "
				run.width += helvWidth(r) * size / 1000
			}
			continue
		}
		ar := isArabicForm(r)
		if len(ln.runs) == 0 || ln.runs[len(ln.runs)-1].arabic != ar {
			ln.runs = append(ln.runs, pdfRun{arabic: ar})
		}
		run := &ln.runs[len(ln.runs)-1]
		if ar {
			if gid, err := cmap.glyph(r); err == nil {
				run.gids = append(run.gids, gid)
				run.width += float64(gl.advance(gid)) * size / 1000
				if gidBase != nil {
					if _, seen := gidBase[gid]; !seen {
						gidBase[gid] = baseFormOf(r)
					}
				}
			}
			continue
		}
		run.text += string(r)
		run.width += helvWidth(r) * size / 1000
	}
	for _, run := range ln.runs {
		ln.width += run.width
	}
	return ln
}

// buildArabicPDF writes a one-column PDF of title + body lines.
func buildArabicPDF(title string, body []string) ([]byte, error) {
	tables, err := pdfFontReady()
	if err != nil {
		return nil, err
	}
	cmap, err := parseCMap(tables["cmap"])
	if err != nil {
		return nil, err
	}
	gl, err := newFontGlyphs(tables)
	if err != nil {
		return nil, err
	}
	// pages: break on height, never split a line
	type page struct {
		lines  []pdfLine
		sizes  []float64
		titles []bool
	}
	gidBase := map[uint16]string{}
	var pages []page
	cur := page{}
	y := pdfPageH - pdfMargin
	addLine := func(text string, size float64, isTitle bool) {
		ln := pdfEncodeLineInto(cmap, gl, text, size, gidBase)
		step := size * 1.7
		if y-step < pdfMargin {
			pages = append(pages, cur)
			cur = page{}
			y = pdfPageH - pdfMargin
		}
		cur.lines = append(cur.lines, ln)
		cur.sizes = append(cur.sizes, size)
		cur.titles = append(cur.titles, isTitle)
		y -= step
	}
	if strings.TrimSpace(title) != "" {
		addLine(title, pdfTitlePt, true)
	}
	for _, l := range body {
		if strings.TrimSpace(l) == "" {
			addLine("", pdfFontPt, false)
			continue
		}
		// wrap on spaces by measured width
		words := strings.Split(l, " ")
		line := ""
		for _, w := range words {
			try := w
			if line != "" {
				try = line + " " + w
			}
			if pdfEncodeLineInto(cmap, gl, try, pdfFontPt, nil).width > pdfPageW-2*pdfMargin && line != "" {
				addLine(line, pdfFontPt, false)
				line = w
			} else {
				line = try
			}
		}
		if line != "" {
			addLine(line, pdfFontPt, false)
		}
	}
	pages = append(pages, cur)

	// one width entry per glyph we actually draw
	used := map[uint16]bool{}
	for _, p := range pages {
		for _, ln := range p.lines {
			for _, run := range ln.runs {
				for _, g := range run.gids {
					used[g] = true
				}
			}
		}
	}
	var wArr strings.Builder
	wArr.WriteString("[")
	first := true
	for g := range used {
		if !first {
			wArr.WriteString(" ")
		}
		first = false
		wArr.WriteString(strconv.Itoa(int(g)) + " [" + strconv.Itoa(int(gl.advance(g))) + "]")
	}
	wArr.WriteString("]")

	// content streams
	streams := make([][]byte, 0, len(pages))
	for _, p := range pages {
		var c bytes.Buffer
		yy := pdfPageH - pdfMargin
		for i, ln := range p.lines {
			size := p.sizes[i]
			x := pdfPageW - pdfMargin - ln.width // RTL: the line starts at the right margin
			if x < pdfMargin {
				x = pdfMargin
			}
			for _, run := range ln.runs {
				if run.arabic {
					if len(run.gids) == 0 {
						x += run.width
						continue
					}
					fmt.Fprintf(&c, "BT /F1 %s Tf %s %s Td <", f2(size), f2(x), f2(yy))
					for _, g := range run.gids {
						fmt.Fprintf(&c, "%04X", g)
					}
					c.WriteString("> Tj ET\n")
				} else {
					if strings.TrimSpace(run.text) == "" {
						x += run.width
						continue
					}
					fmt.Fprintf(&c, "BT /F2 %s Tf %s %s Td (%s) Tj ET\n", f2(size), f2(x), f2(yy), pdfEsc(run.text))
				}
				x += run.width
			}
			yy -= size * 1.7
		}
		var z bytes.Buffer
		zw := zlib.NewWriter(&z)
		zw.Write(c.Bytes())
		zw.Close()
		streams = append(streams, z.Bytes())
	}

	// objects: 1 catalog, 2 pages, 3 type0 font, 4 cid font, 5 descriptor,
	// 6 font file, 7 toUnicode-less cmap name, then per page: page + content
	var objs [][]byte
	add := func(b []byte) int { objs = append(objs, b); return len(objs) }
	catalogID := add(nil)
	pagesID := add(nil)
	fontID := add(nil)
	helvID := add(nil)
	cidID := add(nil)
	descID := add(nil)
	fileID := add(nil)
	uniID := add(nil)

	var pageIDs []int
	for i, st := range streams {
		contentID := add(nil)
		pid := add(nil)
		pageIDs = append(pageIDs, pid)
		_ = i
		objs[contentID-1] = []byte(fmt.Sprintf("<< /Length %d /Filter /FlateDecode >>\nstream\n", len(st)))
		objs[contentID-1] = append(objs[contentID-1], st...)
		objs[contentID-1] = append(objs[contentID-1], []byte("\nendstream")...)
		objs[pid-1] = []byte(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %s %s] /Resources << /Font << /F1 %d 0 R /F2 %d 0 R >> >> /Contents %d 0 R >>",
			pagesID, f2(pdfPageW), f2(pdfPageH), fontID, helvID, contentID))
	}
	var kids []string
	for _, id := range pageIDs {
		kids = append(kids, strconv.Itoa(id)+" 0 R")
	}
	objs[catalogID-1] = []byte(fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesID))
	objs[pagesID-1] = []byte(fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", len(pageIDs), strings.Join(kids, " ")))
	objs[helvID-1] = []byte("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	objs[fontID-1] = []byte(fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /ZaynoxArabic /Encoding /Identity-H /DescendantFonts [%d 0 R] /ToUnicode %d 0 R >>", cidID, uniID))
	objs[cidID-1] = []byte(fmt.Sprintf("<< /Type /Font /Subtype /CIDFontType2 /BaseFont /ZaynoxArabic /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor %d 0 R /DW 600 /W %s /CIDToGIDMap /Identity >>",
		descID, wArr.String()))
	objs[descID-1] = []byte(fmt.Sprintf("<< /Type /FontDescriptor /FontName /ZaynoxArabic /Flags 4 /FontBBox [-100 -300 1200 1100] /ItalicAngle 0 /Ascent 1000 /Descent -300 /CapHeight 700 /StemV 80 /FontFile2 %d 0 R >>", fileID))
	var fbuf bytes.Buffer
	fbuf.WriteString(fmt.Sprintf("<< /Length %d /Length1 %d >>\nstream\n", len(pdfArabicFont), len(pdfArabicFont)))
	fbuf.Write(pdfArabicFont)
	fbuf.WriteString("\nendstream")
	objs[fileID-1] = fbuf.Bytes()
	uni := pdfToUnicode(gidBase)
	var ubuf bytes.Buffer
	fmt.Fprintf(&ubuf, "<< /Length %d >>\nstream\n", len(uni))
	ubuf.Write(uni)
	ubuf.WriteString("\nendstream")
	objs[uniID-1] = ubuf.Bytes()

	var out bytes.Buffer
	out.WriteString("%PDF-1.5\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n", i+1)
		out.Write(o)
		out.WriteString("\nendobj\n")
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, catalogID, xref)
	if !bytes.HasPrefix(out.Bytes(), []byte("%PDF-")) {
		return nil, errors.New("بناء ملف PDF فشل")
	}
	return out.Bytes(), nil
}

// f2 formats a coordinate the way PDF wants it.
func f2(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }

// pdfProjectReport builds the report the owner can hand to someone: the project
// state, the plan with what was accepted, and the spec text, in Arabic.
func (g *Gateway) pdfProjectReport(project string) ([]byte, error) {
	dir := g.projectPath(project)
	if _, err := os.Stat(dir); err != nil {
		return nil, errors.New("المشروع " + project + " مش موجود")
	}
	acc, total, _ := g.Mem.Progress(project)
	var lines []string
	lines = append(lines, "المشروع: "+project)
	lines = append(lines, "التاريخ: "+g.now().Format("2006-01-02 15:04"))
	lines = append(lines, "التقدم: "+strconv.Itoa(acc)+" من "+strconv.Itoa(total)+" نقطة مقبولة")
	lines = append(lines, "")
	if items, err := g.Mem.NextItems(project, 200); err == nil && len(items) > 0 {
		lines = append(lines, "النقاط الجاية في الخطة:")
		for _, it := range items {
			lines = append(lines, "  "+strconv.Itoa(it.Num)+". "+it.Text)
		}
		lines = append(lines, "")
	}
	if b, err := os.ReadFile(filepath.Join(dir, "SPEC.md")); err == nil && len(b) > 0 {
		lines = append(lines, "المواصفات:")
		for _, l := range strings.Split(string(b), "\n") {
			lines = append(lines, strings.TrimRight(l, "\r"))
		}
	}
	return buildArabicPDF("Zaynox - تقرير "+project, lines)
}

// registerPDFExport wires POST /api/export/pdf.
func (g *Gateway) registerPDFExport(mux *http.ServeMux) {
	g.regAPI(mux, "/api/export/pdf", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			writeErr(w, 405, "POST only")
			return
		}
		var in struct{ Project string }
		if !readJSONBody(w, r, &in) || !g.okProject(w, in.Project) {
			return
		}
		pdf, err := g.pdfProjectReport(in.Project)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", "attachment; filename=\"zaynox-"+in.Project+".pdf\"")
		w.Header().Set("X-Font", pdfArabicFontName+" ("+pdfArabicFontLicense+")")
		w.Write(pdf)
	})
}
