package app

// 75: the whole program moves to another device with its files in organised folders, and the
// provider keys stay behind. A bundle with a key in it is how a key ends up on a shared drive.

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPortableBundleCarriesTheWorkAndNeverTheKeys(t *testing.T) {
	g := testGW(t)
	dir := filepath.Join(g.P.Root, "projects", "demo")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644)
	os.WriteFile(filepath.Join(dir, ".env"), []byte("TOKEN=abc"), 0o644)
	g.Mem.AppendItem("demo", "المرحلة 1", "اعمل الصفحة")
	g.addChat("demo", "user", "عايز صفحة")
	g.Accounts = []Account{{ID: "a1", Provider: "p", Label: "حسابي", Key: "sk-SECRET-abc123", Enabled: true}}

	m, path, err := g.portableExport()
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Projects) != 1 || m.Projects[0] != "demo" {
		t.Fatalf("المشاريع لازم تكون جوه النسخة: %+v", m.Projects)
	}
	if m.KeysIncluded {
		t.Fatal("المفاتيح مش بتتنقل")
	}
	if len(m.Needs) == 0 || !strings.Contains(strings.Join(m.Needs, " "), "مفتاحه") {
		t.Fatalf("لازم يقول إن الحسابات محتاجة مفتاحها تاني: %+v", m.Needs)
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var sawManifest, sawProject, sawEnv bool
	for _, f := range zr.File {
		if f.Name == "manifest.json" {
			sawManifest = true
		}
		if strings.HasSuffix(f.Name, "projects/demo/main.go") {
			sawProject = true
		}
		if strings.HasSuffix(f.Name, ".env") {
			sawEnv = true
		}
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		if strings.Contains(string(b), "sk-SECRET-abc123") {
			t.Fatalf("المفتاح طلع جوه النسخة في %s", f.Name)
		}
	}
	if !sawManifest || !sawProject {
		t.Fatalf("النسخة لازم فيها المانيفست وملفات المشروع (manifest %v, project %v)", sawManifest, sawProject)
	}
	if sawEnv {
		t.Fatal(".env عمره ما بيتنقل")
	}
}

func TestPortableImportRestoresIntoAFreshDevice(t *testing.T) {
	g1 := testGW(t)
	dir := filepath.Join(g1.P.Root, "projects", "demo")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644)
	g1.Mem.AppendItem("demo", "المرحلة 1", "اعمل الصفحة")
	g1.addChat("demo", "user", "عايز صفحة")
	_, path, err := g1.portableExport()
	if err != nil {
		t.Fatal(err)
	}

	g2 := testGW(t)
	dry, err := g2.portableImport(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(g2.P.Root, "projects", "demo", "main.go")); err == nil {
		t.Fatal("المعاينة ما بتكتبش حاجة")
	}
	if n, _ := dry["files_written"].(int); n == 0 {
		t.Fatalf("المعاينة لازم تقول كام ملف هيتكتب: %+v", dry)
	}

	out, err := g2.portableImport(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(g2.P.Root, "projects", "demo", "main.go")); err != nil || string(b) != "package main\n" {
		t.Fatalf("ملفات المشروع لازم ترجع: %v", err)
	}
	var n int
	g2.Mem.DB.QueryRow(`SELECT count(*) FROM plan_items WHERE project='demo'`).Scan(&n)
	if n != 1 {
		t.Fatalf("الخطة لازم ترجع: %d", n)
	}
	var msgs int
	g2.Mem.DB.QueryRow(`SELECT count(*) FROM chat_msgs WHERE project='demo'`).Scan(&msgs)
	if msgs != 1 {
		t.Fatalf("المحادثة لازم ترجع: %d", msgs)
	}
	if len(g2.Accounts) != 0 {
		t.Fatalf("الحسابات ما بترجعش بمفاتيحها: %+v", g2.Accounts)
	}
	if n, _ := out["files_written"].(int); n == 0 {
		t.Fatalf("الاسترجاع لازم يقول كام ملف اتكتب: %+v", out)
	}
	// a second import must not duplicate the work
	again, err := g2.portableImport(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := again["rows_added"].(int); n != 0 {
		t.Fatalf("الاسترجاع التاني ما يضاعفش السطور: %+v", again)
	}
}

func TestPortableImportRefusesAFileThatIsNotABundle(t *testing.T) {
	g := testGW(t)
	bad := filepath.Join(t.TempDir(), "x.zip")
	os.WriteFile(bad, []byte("not a zip"), 0o644)
	if _, err := g.portableImport(bad, false); err == nil {
		t.Fatal("ملف مش نسخة لازم يترفض")
	}
}

func TestThePortableRoutesServeExportAndImport(t *testing.T) {
	g := testGW(t)
	w := call(g, "/api/portable/export", map[string]string{})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"sha256"`) || !strings.Contains(w.Body.String(), `"keys_included":false`) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if w := call(g, "/api/portable/import", map[string]string{}); w.Code != 400 {
		t.Fatalf("من غير مسار لازم يرفض: %d %s", w.Code, w.Body.String())
	}
}
