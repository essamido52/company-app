package app

import (
	"archive/zip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestDocTextDocx(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.docx")
	writeZip(t, p, map[string]string{
		"word/document.xml": `<?xml version="1.0"?><w:document xmlns:w="w"><w:body>
			<w:p><w:r><w:t>صفحة تسجيل الدخول</w:t></w:r></w:p>
			<w:p><w:r><w:t>Validation</w:t></w:r><w:r><w:t xml:space="preserve"> للايميل</w:t></w:r></w:p>
		</w:body></w:document>`,
	})
	text, kind, err := docTextFromFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if kind != "docx" {
		t.Fatalf("kind %q", kind)
	}
	if !strings.Contains(text, "صفحة تسجيل الدخول") || !strings.Contains(text, "Validation") {
		t.Fatalf("text missing content: %q", text)
	}
}

func TestDocTextXlsx(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.xlsx")
	writeZip(t, p, map[string]string{
		"xl/sharedStrings.xml": `<?xml version="1.0"?><sst xmlns="x"><si><t>الاسم</t></si><si><t>العمر</t></si></sst>`,
		"xl/worksheets/sheet1.xml": `<?xml version="1.0"?><worksheet xmlns="x"><sheetData>
			<row><c t="s"><v>0</v></c><c t="s"><v>1</v></c></row>
			<row><c t="s"><v>0</v></c><c><v>37</v></c></row>
		</sheetData></worksheet>`,
	})
	text, _, err := docTextFromFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "الاسم | العمر") || !strings.Contains(text, "الاسم | 37") {
		t.Fatalf("rows not extracted: %q", text)
	}
}

func TestDocTextPptx(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.pptx")
	writeZip(t, p, map[string]string{
		"ppt/slides/slide1.xml": `<?xml version="1.0"?><p:sld xmlns:p="p" xmlns:a="a"><a:p><a:r><a:t>العنوان الأول</a:t></a:r></a:p></p:sld>`,
		"ppt/slides/slide2.xml": `<?xml version="1.0"?><p:sld xmlns:p="p" xmlns:a="a"><a:p><a:r><a:t>الشريحة التانية</a:t></a:r></a:p></p:sld>`,
	})
	text, _, err := docTextFromFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "شريحة 1") || !strings.Contains(text, "العنوان الأول") || !strings.Contains(text, "الشريحة التانية") {
		t.Fatalf("slides not extracted: %q", text)
	}
}

func TestDocTextPDFIsHonest(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.pdf")
	os.WriteFile(p, []byte("%PDF-1.4 no streams here"), 0o644)
	_, kind, err := docTextFromFile(p)
	if err == nil || kind != "pdf" || !strings.Contains(err.Error(), "OCR") {
		t.Fatalf("a pdf with no text must be refused with a clear message, got kind=%q err=%v", kind, err)
	}
}

func TestDocTextEndpoint(t *testing.T) {
	g := testGW(t)
	// a file in a project folder: project folders (and the upload folder) are the only places this route reads from
	dir := filepath.Join(g.P.Root, "projects", "demo")
	os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, "a.txt")
	os.WriteFile(p, []byte("نص عادي"), 0o644)
	mux := http.NewServeMux()
	g.registerDocText(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, localReq("GET", "http://127.0.0.1:8787/api/doctext?path="+p, nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "نص عادي") {
		t.Fatalf("endpoint: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, localReq("GET", "http://127.0.0.1:8787/api/doctext/status", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "docx") {
		t.Fatalf("status: %d %s", rec.Code, rec.Body.String())
	}
}
