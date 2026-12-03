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
	good := filepath.Join(docs, "ok.txt")
	os.WriteFile(good, []byte("x"), 0o644)
	if _, err := g.docTextPathAllowed(good); err != nil {
		t.Fatalf("plain document refused: %v", err)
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
	docs := filepath.Join(home, "Documents")
	os.MkdirAll(docs, 0o755)
	// a link to a file that does not exist: its target is unknown, so it is refused
	broken := filepath.Join(docs, "broken.txt")
	if err := os.Symlink(filepath.Join(t.TempDir(), "nope-"+runtime.GOOS), broken); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if _, err := g.docTextPathAllowed(broken); err == nil {
		t.Fatal("a broken symlink was allowed")
	}
	// a folder link that lands outside: files read through it are judged by where they land
	outDir := filepath.Dir(systemFileOutsideHome())
	dl := filepath.Join(docs, "sys")
	if err := os.Symlink(outDir, dl); err != nil {
		t.Skipf("no directory symlinks here: %v", err)
	}
	if _, err := g.docTextPathAllowed(filepath.Join(dl, filepath.Base(systemFileOutsideHome()))); err == nil {
		t.Fatal("a file read through a folder link that lands outside was allowed")
	}
}
