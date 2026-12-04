package app

// A20: project folders only. Every entry point that turns a path from a user, a
// request or a model into a file must refuse every spelling of "outside the project".
// The spellings that only mean something on Windows (drive letters, UNC, \\?\, short
// names, alternate streams) are refused on every OS by the same lexical rules, so they
// are tested here on Linux and again on the Windows run.

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// mkLink makes a symlink, or on Windows falls back to a junction (no privilege needed).
// It fails loudly if neither works: a skipped escape test proves nothing.
func mkLink(t *testing.T, link, target string) {
	t.Helper()
	if err := os.Symlink(target, link); err == nil {
		return
	} else if runtime.GOOS != "windows" {
		t.Fatalf("cannot create symlink: %v", err)
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Fatalf("cannot create a symlink or a junction: %v %s", err, out)
	}
}

// escapeSpellings are relative inputs that must never resolve outside a root.
func escapeSpellings(outside string) map[string]string {
	return map[string]string{
		"absolute outside":          outside,
		"absolute unix":             "/etc/passwd",
		"dot-dot":                   "../x.txt",
		"dot-dot deep":              "a/b/../../../x.txt",
		"backslash traversal":       `..\..\x.txt`,
		"backslash in the middle":   `a\..\..\x.txt`,
		"mixed separators":          `a/..\../x.txt`,
		"drive letter absolute":     `C:\Windows\win.ini`,
		"drive letter forward":      `C:/Windows/win.ini`,
		"other drive":               `D:\data\x.txt`,
		"drive relative":            `C:x.txt`,
		"UNC share":                 `\\server\share\x.txt`,
		"UNC forward":               `//server/share/x.txt`,
		"UNC localhost admin share": `\\localhost\C$\Windows\win.ini`,
		"extended length":           `\\?\C:\Windows\win.ini`,
		"device path":               `\\.\C:\Windows\win.ini`,
		"alternate data stream":     `file.txt:secret`,
		"short name then dot-dot":   `PROGRA~1/../../x.txt`,
		"leading backslash":         `\x.txt`,
		"device name":               `NUL`,
		"device name with ext":      `sub/CON.txt`,
		"trailing dot":              `sub./x.txt`,
		"trailing space":            `sub /x.txt`,
		"empty":                     ``,
		"NUL byte":                  "a\x00b",
		"newline":                   "a\nb",
	}
}

func TestConfinePathRefusesEveryEscapeSpelling(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	os.WriteFile(outside, []byte("secret"), 0o644)
	for name, in := range escapeSpellings(outside) {
		if got, err := confinePath(root, in); err == nil {
			t.Errorf("%s: %q was allowed (%q)", name, in, got)
		}
	}
}

func TestConfinePathKeepsNormalAndShortNamePathsInside(t *testing.T) {
	root := t.TempDir()
	for _, in := range []string{"a.txt", "src/main.go", `src\main.go`, "./src/x.go", "PROGRA~1/file.txt", "dir/new/child.txt"} {
		got, err := confinePath(root, in)
		if err != nil {
			t.Errorf("%q refused: %v", in, err)
			continue
		}
		if r, e := filepath.Rel(root, got); e != nil || strings.HasPrefix(r, "..") {
			t.Errorf("%q resolved outside: %q", in, got)
		}
	}
}

func TestConfinePathRefusesLinksOutAndKeepsLinksInside(t *testing.T) {
	root := t.TempDir()
	outDir := t.TempDir()
	os.WriteFile(filepath.Join(outDir, "secret.txt"), []byte("secret"), 0o644)
	// a folder link that lands outside, and a file read or written through it
	mkLink(t, filepath.Join(root, "out"), outDir)
	for _, in := range []string{"out", "out/secret.txt", "out/new.txt", "out/deep/new.txt"} {
		if got, err := confinePath(root, in); err == nil {
			t.Errorf("%q through a folder link was allowed (%q)", in, got)
		}
	}
	// a file link that lands outside
	if runtime.GOOS != "windows" { // a file symlink needs privilege on Windows; the folder junction case above covers it there
		mkLink(t, filepath.Join(root, "f.txt"), filepath.Join(outDir, "secret.txt"))
		if _, err := confinePath(root, "f.txt"); err == nil {
			t.Error("a file symlink to outside was allowed")
		}
	}
	// a link that points nowhere: target unknown, refused
	mkLink(t, filepath.Join(root, "dangling"), filepath.Join(outDir, "does-not-exist"))
	if _, err := confinePath(root, "dangling"); err == nil {
		t.Error("a dangling link was allowed")
	}
	// a link that stays inside is fine
	os.MkdirAll(filepath.Join(root, "real"), 0o755)
	if runtime.GOOS != "windows" { // a junction inside is refused by design on Windows (reparse points are not trusted)
		mkLink(t, filepath.Join(root, "alias"), filepath.Join(root, "real"))
		if _, err := confinePath(root, "alias/x.txt"); err != nil {
			t.Errorf("a link that stays inside was refused: %v", err)
		}
	}
	// a link to the root's parent
	mkLink(t, filepath.Join(root, "up"), filepath.Dir(root))
	if _, err := confinePath(root, "up/"+filepath.Base(root)+"/x"); err == nil {
		t.Error("a link to the parent folder was allowed")
	}
}

func TestConfineAbs(t *testing.T) {
	root := t.TempDir()
	outDir := t.TempDir()
	os.WriteFile(filepath.Join(root, "ok.txt"), []byte("x"), 0o644)
	if _, err := confineAbs(root, filepath.Join(root, "ok.txt")); err != nil {
		t.Fatalf("a path inside was refused: %v", err)
	}
	for name, p := range map[string]string{
		"outside":     filepath.Join(outDir, "x.txt"),
		"dot-dot out": filepath.Join(root, "..", "x.txt"),
		"nul byte":    filepath.Join(root, "a\x00b"),
	} {
		if _, err := confineAbs(root, p); err == nil {
			t.Errorf("%s: %q was allowed", name, p)
		}
	}
	mkLink(t, filepath.Join(root, "out"), outDir)
	os.WriteFile(filepath.Join(outDir, "s.txt"), []byte("s"), 0o644)
	if _, err := confineAbs(root, filepath.Join(root, "out", "s.txt")); err == nil {
		t.Error("an absolute path through a link that lands outside was allowed")
	}
}

// ---- every entry point ----

func TestEntryPointsRefuseEveryEscape(t *testing.T) {
	g := testGW(t)
	proj := filepath.Join(g.P.Root, "projects", "demo")
	os.MkdirAll(proj, 0o755)
	outDir := t.TempDir()
	outFile := filepath.Join(outDir, "secret.txt")
	os.WriteFile(outFile, []byte("TOP-SECRET"), 0o644)
	mkLink(t, filepath.Join(proj, "linkdir"), outDir)
	cases := escapeSpellings(outFile)
	cases["through a folder link"] = "linkdir/secret.txt"
	cases["write through a folder link"] = "linkdir/new.txt"

	entry := map[string]func(rel string) error{
		// engine writes, dry run, GitHub and zip import, semantic index reads
		"safeJoin": func(rel string) error { _, err := safeJoin(proj, rel); return err },
		// patch apply, diff preview, @mentions, file picker, templates
		"scSafeRel": func(rel string) error { _, err := scSafeRel(proj, rel); return err },
		// the engine's overwrite check reads a fingerprint, so it must not follow a path out
		"conflictCheck": func(rel string) error {
			if changed, _ := conflictCheck(map[string]string{}, proj, rel); !changed {
				return nil
			}
			return errOutsideRoot
		},
		// "explain this file"
		"sdExplainPrompt": func(rel string) error { _, err := sdExplainPrompt(proj, rel); return err },
		// storage viewer and packer
		"allowedPath": func(rel string) error { _, err := g.allowedPath(rel); return err },
		"allowedPath inside a project": func(rel string) error {
			if strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) {
				return errOutsideRoot // not a name under projects/demo: refused by the first form above
			}
			_, err := g.allowedPath("projects/demo/" + rel)
			return err
		},
	}
	for ename, fn := range entry {
		for cname, in := range cases {
			if in == "" { // an empty path is refused by every entry; some report it differently
				continue
			}
			if err := fn(in); err == nil {
				t.Errorf("%s allowed %s: %q", ename, cname, in)
			}
		}
	}
}

func TestDocTextIsProjectFoldersOnly(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	g := testGW(t)
	proj := filepath.Join(g.P.Root, "projects", "demo")
	os.MkdirAll(proj, 0o755)
	os.WriteFile(filepath.Join(proj, "a.txt"), []byte("x"), 0o644)
	if _, err := g.docTextPathAllowed(filepath.Join(proj, "a.txt")); err != nil {
		t.Fatalf("a file in a project folder was refused: %v", err)
	}
	os.MkdirAll(filepath.Join(home, "Documents"), 0o755)
	os.WriteFile(filepath.Join(home, "Documents", "b.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(g.P.Root, "notes.txt"), []byte("x"), 0o644)
	for name, p := range map[string]string{
		"home documents":      filepath.Join(home, "Documents", "b.txt"),
		"app root file":       filepath.Join(g.P.Root, "notes.txt"),
		"app data folder":     filepath.Join(g.P.Data(), "x.txt"),
		"another project dir": filepath.Join(g.P.Root, "projects", "..", "notes.txt"),
		"system file":         systemFileOutsideHome(),
		"drive letter":        `D:\data\x.txt`,
		"UNC":                 `\\server\share\x.txt`,
		"extended length":     `\\?\C:\Windows\win.ini`,
	} {
		if got, err := g.docTextPathAllowed(p); err == nil {
			t.Errorf("%s: %q was allowed (%q)", name, p, got)
		}
	}
	// a link in a project that lands outside
	outDir := t.TempDir()
	os.WriteFile(filepath.Join(outDir, "s.txt"), []byte("s"), 0o644)
	mkLink(t, filepath.Join(proj, "out"), outDir)
	if got, err := g.docTextPathAllowed(filepath.Join(proj, "out", "s.txt")); err == nil {
		t.Errorf("a read through a project link that lands outside was allowed (%q)", got)
	}
}

// ---- walkers never read through a link ----

func TestProjectWalkersDoNotReadThroughLinks(t *testing.T) {
	proj := t.TempDir()
	outDir := t.TempDir()
	const secret = "OUTSIDE-SECRET-CONTENT-123"
	os.WriteFile(filepath.Join(outDir, "secret.txt"), []byte(secret+"\n"), 0o644)
	os.WriteFile(filepath.Join(proj, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644)
	mkLink(t, filepath.Join(proj, "linkdir"), outDir)
	if runtime.GOOS != "windows" { // a file symlink needs privilege on Windows; the folder junction above covers it there
		mkLink(t, filepath.Join(proj, "linkfile.txt"), filepath.Join(outDir, "secret.txt"))
	}

	files, _, err := collectProjectFiles(proj)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.Contains(f.Path, "link") {
			t.Errorf("export package included %q", f.Path)
		}
	}
	res := repoPack(proj, "demo")
	if strings.Contains(res.Text, secret) {
		t.Error("repo pack contains a file that lives outside the project")
	}
	dst := t.TempDir()
	if err := copyTree(proj, dst); err != nil {
		t.Fatal(err)
	}
	filepath.Walk(dst, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), secret) {
				t.Errorf("copyTree copied outside content into %s", p)
			}
		}
		return nil
	})
	sdWalk(proj, func(path, rel string, size int64) {
		if strings.Contains(rel, "link") {
			t.Errorf("sdWalk visited %q", rel)
		}
	})
}

// ---- names that come from outside ----

func TestRemoteAndUploadNamesCannotBecomePaths(t *testing.T) {
	for _, in := range []string{"../../evil", `..\..\evil`, "a/b", `a\b`, "C:evil", "x:stream", "..", ".", "", "../", "con/../../x"} {
		n := scSkillFileName(in)
		if strings.ContainsAny(n, `/\:`) || n == ".." || n == "." || n == "" || strings.HasPrefix(n, ".") {
			t.Errorf("skill file name %q -> %q can act as a path", in, n)
		}
		u := scSafeUploadName(in)
		if strings.ContainsAny(u, `/\:`) || u == ".." || u == "." {
			t.Errorf("upload name %q -> %q can act as a path", in, u)
		}
	}
}

// ---- over HTTP: the file endpoints ----

func TestFileEndpointsRefuseEscapes(t *testing.T) {
	g := testGW(t)
	proj := filepath.Join(g.P.Root, "projects", "demo")
	os.MkdirAll(proj, 0o755)
	outDir := t.TempDir()
	os.WriteFile(filepath.Join(outDir, "secret.txt"), []byte("TOP-SECRET"), 0o644)
	os.WriteFile(filepath.Join(proj, "ok.txt"), []byte("fine"), 0o644)
	mkLink(t, filepath.Join(proj, "linkdir"), outDir)

	mux := http.NewServeMux()
	g.registerCompany(mux)
	get := func(url string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, localReq("GET", "http://127.0.0.1"+url, nil))
		return w
	}
	if w := get("/api/run/file?project=demo&path=ok.txt"); w.Code != 200 || !strings.Contains(w.Body.String(), "fine") {
		t.Fatalf("a normal read failed: %d %s", w.Code, w.Body.String())
	}
	for name, p := range map[string]string{
		"dot-dot": "../../x", "backslash": `..\..\x`, "drive": `C:\Windows\win.ini`, "unc": `\\h\s\x`,
		"absolute": filepath.Join(outDir, "secret.txt"), "link": "linkdir/secret.txt", "stream": "ok.txt:s",
	} {
		w := get("/api/run/file?project=demo&path=" + url.QueryEscape(p))
		if w.Code == 200 || strings.Contains(w.Body.String(), "TOP-SECRET") {
			t.Errorf("%s: %q answered %d %s", name, p, w.Code, w.Body.String())
		}
	}
}

// Windows only: a junction (a reparse point Go does not follow as a symlink) must be
// refused as a path part and skipped by walkers. On other systems there is nothing to make.
func TestWindowsJunctionIsRefused(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Log("junctions exist only on Windows; this runs on the Windows leg")
		return
	}
	root := t.TempDir()
	outDir := t.TempDir()
	os.WriteFile(filepath.Join(outDir, "secret.txt"), []byte("TOP-SECRET"), 0o644)
	jn := filepath.Join(root, "jn")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", jn, outDir).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J failed: %v %s", err, out)
	}
	for _, in := range []string{"jn", "jn/secret.txt", "jn/new.txt"} {
		if got, err := confinePath(root, in); err == nil {
			t.Errorf("%q through a junction was allowed (%q)", in, got)
		}
	}
	files, _, _ := collectProjectFiles(root)
	for _, f := range files {
		t.Errorf("export package walked into a junction: %s", f.Path)
	}
}
