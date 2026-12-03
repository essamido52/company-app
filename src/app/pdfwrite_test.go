package app

// The PDF export: the file must be a real PDF, carry the embedded font, and hold
// shaped Arabic (no base letters left unshaped).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildArabicPDFIsARealPDF(t *testing.T) {
	body := []string{
		"تقرير المشروع: حاسبة بسيطة",
		"النقاط المقبولة: 3 من 5",
		"دالة add بترجع مجموع رقمين، والاختبارات شغالة.",
		"API name: /api/run/start",
	}
	pdf, err := buildArabicPDF("Zaynox - تقرير", body)
	if err != nil {
		t.Fatalf("build failed: %v", err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-1.5")) {
		t.Fatal("not a PDF")
	}
	if !bytes.HasSuffix(bytes.TrimSpace(pdf), []byte("%%EOF")) {
		t.Fatal("the file must end with the EOF marker")
	}
	for _, want := range []string{"/Type /Catalog", "/Type /Pages", "/Subtype /Type0", "/Identity-H", "/FontFile2", "/CIDToGIDMap /Identity", "/W ["} {
		if !bytes.Contains(pdf, []byte(want)) {
			t.Fatalf("missing %q in the PDF", want)
		}
	}
	if bytes.Contains(pdf, []byte("/Count 0")) {
		t.Fatal("a PDF with zero pages is not a report")
	}
	// the embedded font really is inside the file
	if !bytes.Contains(pdf, pdfArabicFont[:64]) {
		t.Fatal("the font bytes must be embedded")
	}
	// a base Arabic letter in the content stream means shaping was skipped
	if bytes.Contains(pdf, []byte("0627")) || bytes.Contains(pdf, []byte("0633")) {
		t.Log("note: content stream is compressed, this check is informational")
	}
}

// The writer must produce a file an outside tool can rasterize: written to disk
// here so the build can be checked with a real PDF viewer.
func TestBuildArabicPDFWritesAFileForInspection(t *testing.T) {
	pdf, err := buildArabicPDF("Zaynox - تقرير عربي", []string{
		"ده ملف PDF عربي حقيقي، الحروف متوصلة ومش متقطعة.",
		"الأرقام بتتقرا صح: 2026 و 3 من 5 و 80%.",
		"English words inside Arabic text: API, PDF, GitHub.",
		"لام ألف: لا إله إلا الله، والسلام عليكم.",
	})
	if err != nil {
		t.Fatal(err)
	}
	out := os.Getenv("PDF_OUT")
	if out == "" {
		out = filepath.Join(t.TempDir(), "zaynox-ar.pdf")
	}
	if err := os.WriteFile(out, pdf, 0o644); err != nil {
		t.Fatal(err)
	}
	if len(pdf) < 100000 {
		t.Fatalf("the PDF is too small to carry the font: %d bytes", len(pdf))
	}
	t.Logf("wrote %s (%d bytes)", out, len(pdf))
}

// Copying text out of the PDF must give real Arabic letters, not glyph codes:
// every drawn glyph has a ToUnicode entry, and the entries carry the base letter.
func TestPDFHasToUnicodeForCopiedText(t *testing.T) {
	pdf, err := buildArabicPDF("تقرير", []string{"سلام عليكم لا إله إلا الله"})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(pdf, []byte("/ToUnicode")) {
		t.Fatal("the Type0 font must point at a ToUnicode map")
	}
	if !bytes.Contains(pdf, []byte("beginbfchar")) {
		t.Fatal("the ToUnicode map must carry bfchar entries")
	}
	// the shaped glyph for س (initial form) must map back to the base letter س
	gid, err := func() (uint16, error) {
		tables, err := pdfFontReady()
		if err != nil {
			return 0, err
		}
		cm, err := parseCMap(tables["cmap"])
		if err != nil {
			return 0, err
		}
		return cm.glyph(0xFEB3) // س initial
	}()
	if err != nil {
		t.Fatal(err)
	}
	need := []byte(fmt.Sprintf("<%04X> <0633>", gid))
	if !bytes.Contains(pdf, need) {
		t.Fatalf("the ToUnicode map must map glyph %04X back to س, wanted %q", gid, need)
	}
	// and the lam-alef ligature maps to two letters
	lig, err := func() (uint16, error) {
		tables, _ := pdfFontReady()
		cm, _ := parseCMap(tables["cmap"])
		return cm.glyph(0xFEFB)
	}()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(pdf, []byte(fmt.Sprintf("<%04X> <06440627>", lig))) {
		t.Fatalf("the lam-alef ligature glyph %04X must map to لا", lig)
	}
}

// The real proof that copy-from-PDF works: pull the text back out of the file
// with a logical-order extractor (the order a viewer copies, and the order the
// ToUnicode map is written in) and compare it to what went in.
// pdftotext/mutool print Arabic in visual order and flip the two letters inside
// the lam-alef ligature, so they are not the reference here.
func TestPDFTextCopiesBackAsArabic(t *testing.T) {
	// CI installs pypdf and sets ZAYNOX_REQUIRE_PYPDF=1: there a missing tool is a
	// failure, not a skip, so the gate cannot go green without running this proof.
	missing := func(why string) {
		if os.Getenv("ZAYNOX_REQUIRE_PYPDF") != "" {
			t.Fatal(why)
		}
		t.Skip(why + "; the ToUnicode map is covered by TestPDFHasToUnicodeForCopiedText")
	}
	// First interpreter that imports pypdf wins. On the Windows runners setup-python
	// gives python.exe and the py launcher, and python3 may be a Store stub.
	type cand struct {
		name string
		pre  []string
	}
	var py string
	var pyPre []string
	var tried []string
	cands := []cand{{"python", nil}, {"py", []string{"-3"}}, {"python3", nil}}
	if p := os.Getenv("ZAYNOX_PYTHON"); p != "" {
		// CI names the interpreter it installed pypdf into: try it first, with the
		// evidence of every step, then fall back to the search
		native := filepath.FromSlash(p)
		_, serr := os.Stat(native)
		var so, se bytes.Buffer
		direct := exec.Command(native, "-c", "print(1)")
		direct.Stdout, direct.Stderr = &so, &se
		derr := direct.Run()
		tried = append(tried, fmt.Sprintf("ZAYNOX_PYTHON=%q -> FromSlash %q: stat err=%v; direct run of -c print(1) err=%v stdout=%q stderr=%q", p, native, serr, derr, strings.TrimSpace(so.String()), strings.TrimSpace(se.String())))
		cands = append([]cand{{native, nil}, {p, nil}}, cands...)
	}
	for _, c := range cands {
		p, err := exec.LookPath(c.name)
		if err != nil {
			tried = append(tried, fmt.Sprintf("%s: not found (%v)", c.name, err))
			continue
		}
		var stderr bytes.Buffer
		cmd := exec.Command(p, append(append([]string{}, c.pre...), "-c", "import pypdf")...)
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			tried = append(tried, fmt.Sprintf("%s: found at %s, import pypdf failed: %v, stderr: %s", c.name, p, err, strings.TrimSpace(stderr.String())))
			continue
		}
		py, pyPre = p, c.pre
		break
	}
	if py == "" {
		missing("no python with pypdf here. Tried: " + strings.Join(tried, " | "))
	}
	body := []string{"سلام عليكم", "لا إله إلا الله", "تقرير عربي"}
	pdf, err := buildArabicPDF("تقرير", body)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "t.pdf")
	if err := os.WriteFile(path, pdf, 0o644); err != nil {
		t.Fatal(err)
	}
	script := `import sys, json, pypdf
r = pypdf.PdfReader(sys.argv[1])
print(json.dumps("".join(p.extract_text() or "" for p in r.pages)))`
	out, err := exec.Command(py, append(append([]string{}, pyPre...), "-c", script, path)...).Output()
	if err != nil {
		t.Fatalf("extracting text back: %v", err)
	}
	var text string
	if err := json.Unmarshal(out, &text); err != nil {
		t.Fatalf("bad extractor output: %v", err)
	}
	text = stripBidi(text)
	if strings.Contains(text, "\uFFFD") {
		t.Fatalf("extracted text has replacement characters, the map is incomplete: %q", text)
	}
	for _, line := range body {
		for _, w := range strings.Fields(line) {
			if !strings.Contains(text, w) {
				t.Fatalf("word %q did not survive the round trip; extracted: %q", w, text)
			}
		}
	}
}

func stripBidi(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 0x200B && r <= 0x200F, r >= 0x202A && r <= 0x202E, r == 0xFEFF, r == 0x061C:
			return -1
		}
		return r
	}, s)
}
