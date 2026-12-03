package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// pdfAssemble builds a minimal PDF around the given objects, so these tests can
// feed the extractor exactly the shapes real writers produce.
func pdfAssemble(objs ...string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	for i, o := range objs {
		b.WriteString(strconv.Itoa(i+1) + " 0 obj\n" + o + "\nendobj\n")
	}
	b.WriteString("trailer\n<< /Root 1 0 R >>\n%%EOF\n")
	return b.Bytes()
}

func writeTempPDF(t *testing.T, b []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "doc.pdf")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestPDFExtractArabicRoundTrip is the end to end case: the app writes an Arabic
// PDF with Identity-H text and its own ToUnicode map, and the extractor has to
// read the Arabic back. Before the ToUnicode parsing this returned glyph numbers.
func TestPDFExtractArabicRoundTrip(t *testing.T) {
	pdf, err := buildArabicPDF("تقرير المشروع", []string{"حساب الضريبة على الفاتورة قبل الخصم", "المراجعة الذاتية خلصت"})
	if err != nil {
		t.Fatal(err)
	}
	path := writeTempPDF(t, pdf)
	got, err := pdfTextFromFile(path)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	for _, want := range []string{"حساب", "الضريبة", "الفاتورة", "المراجعة"} {
		if !strings.Contains(got, want) {
			t.Fatalf("extracted text is missing %q.\ngot: %s", want, got)
		}
	}
	if strings.Contains(got, "\x00") {
		t.Fatalf("extracted text carries glyph zeros: %q", got)
	}
}

// TestPDFExtractASCII85 proves a stream written with the ASCII85 filter is decoded
// instead of being skipped.
func TestPDFExtractASCII85(t *testing.T) {
	content := "BT /F1 12 Tf (Hello ASCII85) Tj ET"
	enc := ascii85Encode([]byte(content))
	pdf := pdfAssemble(
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Contents 4 0 R >>",
		"<< /Length "+strconv.Itoa(len(enc))+" /Filter /ASCII85Decode >>\nstream\n"+enc+"\nendstream",
	)
	got, err := pdfTextFromFile(writeTempPDF(t, pdf))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if !strings.Contains(got, "Hello ASCII85") {
		t.Fatalf("ASCII85 stream was not decoded, got %q", got)
	}
}

// TestPDFExtractSkipsFontBytes proves the bytes of an embedded font program are
// never read as page text. They used to show up as garbage in the output.
func TestPDFExtractSkipsFontBytes(t *testing.T) {
	fontPayload := "BT (GLYPHBYTESLEAKED) Tj ET"
	pdf := pdfAssemble(
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		"<< /Length 40 >>\nstream\nBT /F1 12 Tf (Real page text) Tj ET\nendstream",
		"<< /Type /Font /Subtype /TrueType /FontFile2 6 0 R >>",
		"<< /Length "+strconv.Itoa(len(fontPayload))+" /Length1 1234 >>\nstream\n"+fontPayload+"\nendstream",
	)
	got, err := pdfTextFromFile(writeTempPDF(t, pdf))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if !strings.Contains(got, "Real page text") {
		t.Fatalf("page text missing, got %q", got)
	}
	if strings.Contains(got, "GLYPHBYTESLEAKED") {
		t.Fatalf("embedded font bytes leaked into the text: %q", got)
	}
}

// TestPDFExtractHexThroughToUnicode proves a hex <...> string is mapped through the
// document's CMap, which is the path every Arabic PDF takes.
func TestPDFExtractHexThroughToUnicode(t *testing.T) {
	cmap := "/CIDInit /ProcSet findresource begin\nbegincmap\n1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n2 beginbfchar\n<0001> <0627>\n<0002> <0628>\nendbfchar\nendcmap\n"
	pdf := pdfAssemble(
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Contents 4 0 R >>",
		"<< /Length 40 >>\nstream\nBT /F1 12 Tf <00010002> Tj ET\nendstream",
		"<< /Length "+strconv.Itoa(len(cmap))+" >>\nstream\n"+cmap+"\nendstream",
	)
	got, err := pdfTextFromFile(writeTempPDF(t, pdf))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if !strings.Contains(got, "اب") {
		t.Fatalf("hex text was not mapped through ToUnicode, got %q", got)
	}
}

// TestPDFASCII85RoundTrip proves the decoder itself, including the short final
// group that every real payload ends with.
func TestPDFASCII85RoundTrip(t *testing.T) {
	for _, s := range []string{"a", "ab", "abc", "abcd", "abcde", "Hello, PDF world! 12345"} {
		enc := ascii85Encode([]byte(s))
		got, err := pdfASCII85([]byte(enc))
		if err != nil {
			t.Fatalf("%q: %v", s, err)
		}
		if string(got) != s {
			t.Fatalf("%q decoded as %q", s, got)
		}
	}
}

// ascii85Encode is the encoder the tests need to build a filtered stream. The
// decoder under test never encodes, so this lives here.
func ascii85Encode(b []byte) string {
	var out strings.Builder
	for i := 0; i < len(b); i += 4 {
		var grp [4]byte
		n := copy(grp[:], b[i:])
		var v uint32
		for _, c := range grp {
			v = v<<8 | uint32(c)
		}
		if n == 4 && v == 0 {
			out.WriteByte('z')
			continue
		}
		var enc [5]byte
		for k := 4; k >= 0; k-- {
			enc[k] = byte(v%85) + '!'
			v /= 85
		}
		out.Write(enc[:n+1])
	}
	out.WriteString("~>")
	return out.String()
}
