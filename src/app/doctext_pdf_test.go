package app

import (
	"bytes"
	"compress/zlib"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makePDF(t *testing.T, content string, flate bool, extra string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "a.pdf")
	var payload []byte
	if flate {
		var buf bytes.Buffer
		zw := zlib.NewWriter(&buf)
		zw.Write([]byte(content))
		zw.Close()
		payload = buf.Bytes()
	} else {
		payload = []byte(content)
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	b.WriteString(extra)
	dict := "<< /Length " + itoaSD(len(payload)) + " >>"
	if flate {
		dict = "<< /Length " + itoaSD(len(payload)) + " /Filter /FlateDecode >>"
	}
	b.WriteString("1 0 obj\n" + dict + "\nstream\n")
	b.Write(payload)
	b.WriteString("\nendstream\nendobj\n%%EOF\n")
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPDFTextPlainStream(t *testing.T) {
	p := makePDF(t, "BT /F1 12 Tf 72 720 Td (صفحة تسجيل الدخول) Tj ET", false, "")
	text, kind, err := docTextFromFile(p)
	if err != nil || kind != "pdf" {
		t.Fatalf("kind=%q err=%v", kind, err)
	}
	if !strings.Contains(text, "صفحة تسجيل الدخول") {
		t.Fatalf("text not extracted: %q", text)
	}
}

func TestPDFTextFlateStream(t *testing.T) {
	p := makePDF(t, "BT (Hello from a compressed stream) Tj ET", true, "")
	text, _, err := docTextFromFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "Hello from a compressed stream") {
		t.Fatalf("compressed text not extracted: %q", text)
	}
}

func TestPDFScannedIsHonest(t *testing.T) {
	p := makePDF(t, "q 200 0 0 200 0 0 cm /Im0 Do Q", false, "")
	_, _, err := docTextFromFile(p)
	if err == nil || !strings.Contains(err.Error(), "OCR") {
		t.Fatalf("a scanned PDF must say it needs OCR, got %v", err)
	}
}

func TestPDFEncryptedIsRefused(t *testing.T) {
	p := makePDF(t, "BT (secret) Tj ET", false, "trailer << /Encrypt 5 0 R >>\n")
	_, _, err := docTextFromFile(p)
	if err == nil || !strings.Contains(err.Error(), "مشفّر") {
		t.Fatalf("encrypted PDF must be refused, got %v", err)
	}
}
