package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The path guard must refuse anything outside the allowed folders however the path
// is spelled. The Windows spellings only exist on Windows; the dot-dot cases run
// everywhere.
func TestDocTextPathSpellings(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	g := testGW(t)
	docs := filepath.Join(home, "Documents")
	if err := os.MkdirAll(docs, 0o755); err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(g.P.Root, "projects", "demo")
	os.MkdirAll(proj, 0o755)
	good := filepath.Join(proj, "ok.txt")
	os.WriteFile(good, []byte("x"), 0o644)
	if _, err := g.docTextPathAllowed(good); err != nil {
		t.Fatalf("a document inside a project folder refused: %v", err)
	}
	// project folders only (A20): the home folder is no longer readable through doctext
	homeDoc := filepath.Join(docs, "home.txt")
	os.WriteFile(homeDoc, []byte("x"), 0o644)
	if _, err := g.docTextPathAllowed(homeDoc); err == nil {
		t.Fatal("a file in the home folder was readable, but only project folders are allowed")
	}
	outside := systemFileOutsideHome()
	sep := string(filepath.Separator)
	bad := map[string]string{
		"dot-dot up out of home": docs + sep + ".." + sep + ".." + sep + ".." + sep + ".." + sep + ".." + sep + ".." + sep + strings.TrimLeft(filepath.ToSlash(outside), "/"),
		"absolute system file":   outside,
		"secret name in home":    filepath.Join(docs, "id_rsa"),
		"ssh folder via dot-dot": filepath.Join(docs, "..", ".ssh", "config"),
	}
	if runtime.GOOS == "windows" {
		bad["drive absolute"] = `C:\Windows\win.ini`
		bad["drive absolute forward slashes"] = "C:/Windows/win.ini"
		bad["UNC share"] = `\\server\share\secret.txt`
		bad["UNC localhost admin share"] = `\\localhost\C$\Windows\win.ini`
		bad["mixed separators out of home"] = docs + `\..\..\..\..\..\..\Windows/win.ini`
		bad["dot-dot backslash"] = docs + `\..\..\..\..\..\..\Windows\win.ini`
		bad["8.3 short name of a system file"] = `C:\PROGRA~1\desktop.ini`
		bad["extended-length prefix"] = `\\?\C:\Windows\win.ini`
		bad["device path"] = `\\.\C:\Windows\win.ini`
	}
	for name, p := range bad {
		if got, err := g.docTextPathAllowed(p); err == nil {
			t.Errorf("%s: %q was allowed (resolved to %q)", name, p, got)
		}
	}
}

func TestDocTextRefusesBrokenAndJunctionLinks(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	g := testGW(t)
	docs := filepath.Join(g.P.Root, "projects", "demo")
	os.MkdirAll(docs, 0o755)
	// a link to a file that does not exist: its target is unknown, so it is refused
	broken := filepath.Join(docs, "broken.txt")
	mkLink(t, broken, filepath.Join(t.TempDir(), "nope-"+runtime.GOOS))
	if _, err := g.docTextPathAllowed(broken); err == nil {
		t.Fatal("a broken symlink was allowed")
	}
	// a folder link that lands outside: files read through it are judged by where they land
	outDir := filepath.Dir(systemFileOutsideHome())
	dl := filepath.Join(docs, "sys")
	mkLink(t, dl, outDir)
	if _, err := g.docTextPathAllowed(filepath.Join(dl, filepath.Base(systemFileOutsideHome()))); err == nil {
		t.Fatal("a file read through a folder link that lands outside was allowed")
	}
}

// A document whose zip entry names use backslashes (a Windows-produced archive) must still
// read: the exact-name lookup used to find nothing and the document came out empty.
func TestDocTextReadsBackslashEntryNames(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "win.docx")
	writeZip(t, p, map[string]string{
		`word\document.xml`: `<?xml version="1.0"?><w:document xmlns:w="w"><w:body>
			<w:p><w:r><w:t>Validation للايميل</w:t></w:r></w:p>
		</w:body></w:document>`,
	})
	text, kind, err := docTextFromFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if kind != "docx" {
		t.Fatalf("kind %q", kind)
	}
	if !strings.Contains(text, "Validation") {
		t.Fatalf("a backslash entry name must still be read: %q", text)
	}
}
