package app

// Red team round 5: eight defects, one test each, so a fix cannot quietly come back.

import (
	"archive/zip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"
)

// 1. A .gitignore rule that names a nested path (sub/private.txt) must match that file.
// It used to match nothing, so the file went into the pack and into the model.
func TestRepoPackIgnoresANestedGitignoreRule(t *testing.T) {
	dir := t.TempDir()
	fWrite(t, dir, ".gitignore", "sub/private.txt\ndocs/*.md\n*.log\n")
	fWrite(t, dir, "sub/private.txt", "TOPSECRET-LINE")
	fWrite(t, dir, "docs/notes.md", "NESTED-DOC")
	fWrite(t, dir, "run.log", "log line")
	fWrite(t, dir, "main.go", "package main\n")
	res := repoPack(dir, "demo")
	for _, secret := range []string{"TOPSECRET-LINE", "NESTED-DOC", "log line"} {
		if strings.Contains(res.Text, secret) {
			t.Fatalf("an ignored file reached the pack (%s):\n%s", secret, res.Text)
		}
	}
	if !strings.Contains(res.Text, "package main") {
		t.Fatal("the real source file must stay in the pack")
	}
}

// 2. A real key is a real key: inside a test file, and on a line that mentions test.
func TestSecretsScanReportsKeysInTestsAndOnTestLines(t *testing.T) {
	dir := t.TempDir()
	key := "AKIA" + "QW7RTY2UIO4PLK9J"
	fWrite(t, dir, "a_test.go", "var k = \""+key+"\"\n")
	fWrite(t, dir, "cfg.go", "// test key, do not ship\nvar k = \""+key+"\"\n")
	rep := SecretScanDir(dir)
	seen := map[string]bool{}
	for _, f := range rep.Files {
		seen[f.File] = true
	}
	if !seen["a_test.go"] {
		t.Fatalf("a key inside a test file was hidden: %+v", rep.Files)
	}
	if !seen["cfg.go"] {
		t.Fatalf("a key on a line that says test was hidden: %+v", rep.Files)
	}
	dir2 := t.TempDir()
	fWrite(t, dir2, "cfg.go", "var ex = \"AKIA"+"EXAMPLEEXAMPLE12\"\n")
	if rep2 := SecretScanDir(dir2); rep2.Total != 0 {
		t.Fatalf("a genuine sample value must stay ignored: %+v", rep2.Files)
	}
}

// 3. Slide and sheet order is 1,2,10, and a formula cell shows its value, not the formula.
func TestDocTextKeepsPartOrderAndFormulaValues(t *testing.T) {
	dir := t.TempDir()
	pptx := filepath.Join(dir, "d.pptx")
	pf, err := os.Create(pptx)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(pf)
	for _, name := range []string{"ppt/slides/slide2.xml", "ppt/slides/slide10.xml"} {
		body := "TWO"
		if strings.Contains(name, "slide10") {
			body = "TEN"
		}
		w, _ := zw.Create(name)
		w.Write([]byte(`<p:sld><a:p><a:r><a:t>` + body + `</a:t></a:r></a:p></p:sld>`))
	}
	zw.Close()
	pf.Close()
	text, _, err := docTextFromFile(pptx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Index(text, "TWO") > strings.Index(text, "TEN") {
		t.Fatalf("slide 10 came before slide 2:\n%s", text)
	}

	xlsx := filepath.Join(dir, "d.xlsx")
	xf, err := os.Create(xlsx)
	if err != nil {
		t.Fatal(err)
	}
	zw = zip.NewWriter(xf)
	w, _ := zw.Create("xl/sharedStrings.xml")
	w.Write([]byte(`<sst><si><t>hello</t></si></sst>`))
	w2, _ := zw.Create("xl/worksheets/sheet2.xml")
	w2.Write([]byte(`<worksheet><sheetData><row r="1"><c r="A1"><f>SUM(B1:B2)</f><v>3</v></c><c r="B1" t="s"><v>0</v></c></row></sheetData></worksheet>`))
	w3, _ := zw.Create("xl/worksheets/sheet10.xml")
	w3.Write([]byte(`<worksheet><sheetData><row r="1"><c r="A1"><v>10</v></c></row></sheetData></worksheet>`))
	zw.Close()
	xf.Close()
	text, _, err = docTextFromFile(xlsx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "SUM(") {
		t.Fatalf("the formula text was merged into the value:\n%s", text)
	}
	if !strings.Contains(text, "3 | hello") {
		t.Fatalf("the formula cell must show its value:\n%s", text)
	}
	if strings.Index(text, "--- شيت 1 ---") > strings.Index(text, "--- شيت 2 ---") {
		t.Fatalf("sheet 10 came before sheet 2:\n%s", text)
	}
}

// 4. Replay without network must not reach the network, even for a route nobody listed.
func TestReplayRunNeverTouchesTheNetwork(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Write([]byte("live"))
	}))
	defer srv.Close()

	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/netcheck", func(w http.ResponseWriter, r *http.Request) {
		resp, err := http.Get(srv.URL)
		if err != nil {
			w.Write([]byte("offline: " + err.Error()))
			return
		}
		resp.Body.Close()
		w.Write([]byte("live"))
	})
	for _, e := range []ReplayEntry{
		{Name: "netcheck", Method: "GET", Path: "/api/netcheck", Status: 200, RespBody: "live"},
		{Name: "websearch", Method: "GET", Path: "/api/websearch?q=x", Status: 200, RespBody: "{}"},
		{Name: "embed", Method: "POST", Path: "/v1/embeddings", Status: 200, RespBody: "{}"},
		{Name: "mcpadd", Method: "POST", Path: "/api/mcp/add", Status: 200, RespBody: "{}"},
	} {
		if err := g.ReplaySave(e); err != nil {
			t.Fatal(err)
		}
	}
	res := g.ReplayRun(mux)
	if n := atomic.LoadInt32(&hits); n != 0 {
		t.Fatalf("replay made %d live call(s)", n)
	}
	results := map[string]string{}
	for _, d := range res {
		results[d.Name] = d.Result
	}
	if results["websearch"] != "skipped" || results["embed"] != "skipped" || results["mcpadd"] != "skipped" {
		t.Fatalf("network routes must be skipped: %+v", res)
	}
	if offlineReplay.Load() {
		t.Fatal("the offline flag must be cleared after the run")
	}
}

// 5. A byte budget must not cut a character in half.
func TestUTF8ClipKeepsCharactersWhole(t *testing.T) {
	s := strings.Repeat("مرحبا بالعالم ", 20)
	for n := 1; n < 60; n++ {
		c := utf8clip(s, n)
		if len(c) > n || !utf8.ValidString(c) {
			t.Fatalf("utf8clip(%d) produced %q", n, c)
		}
		tail := utf8tail(s, n)
		if len(tail) > n || !utf8.ValidString(tail) {
			t.Fatalf("utf8tail(%d) produced %q", n, tail)
		}
	}
	out := strings.Repeat("س", 3000) // 6000 bytes
	if got := utf8clip(out, 4000); !utf8.ValidString(got) {
		t.Fatal("command output truncation left invalid UTF-8")
	}
}

// 6. Editing a CRLF file must not rewrite every line ending.
func TestPatchApplyKeepsCRLF(t *testing.T) {
	dir := t.TempDir()
	fWrite(t, dir, "app.py", "a\r\nb\r\nc\r\n")
	patch := "*** Begin Patch\n*** Update File: app.py\n@@\n a\n b\n+print(4)\n*** End Patch\n"
	ops, err := scParsePatch(patch)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scApplyPatch(dir, ops); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "app.py"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	if !strings.Contains(got, "print(4)\r\n") {
		t.Fatalf("the edit was not applied: %q", got)
	}
	if strings.Count(got, "\r\n") != 4 || strings.Count(got, "\n") != 4 {
		t.Fatalf("line endings were rewritten: %q", got)
	}
}

// 7. ast-grep older than 0.50.0 (or of unknown version) is never run on a project.
func TestAstGrepVersionGate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ENV-SKIP: the fake ast-grep here is a shell script")
	}
	dir := t.TempDir()
	fWrite(t, dir, "a.py", "print(1)\n")
	old := fakeAstGrep(t, "ast-grep 0.38.5")
	t.Setenv("PATH", old+string(os.PathListSeparator)+os.Getenv("PATH"))
	rep, err := StructRun(dir, "python", "print($A)", "", false, false, "astgrep")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Engine != "native" {
		t.Fatalf("engine after an old ast-grep: %s", rep.Engine)
	}
	if !strings.Contains(strings.Join(rep.Notes, " "), "GHSA-cmvf-x8f7-rvp6") {
		t.Fatalf("the reason must be in the notes: %+v", rep.Notes)
	}

	newer := fakeAstGrep(t, "ast-grep 0.50.1")
	t.Setenv("PATH", newer+string(os.PathListSeparator)+os.Getenv("PATH"))
	if ok, ver := astGrepSafe(dir); !ok {
		t.Fatalf("a safe ast-grep was rejected (%s)", ver)
	}
}

// fakeAstGrep writes an executable that prints one line, and returns its folder.
func fakeAstGrep(t *testing.T, line string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "ast-grep")
	if err := os.WriteFile(p, []byte("#!/bin/sh\necho '"+line+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// 8. A Windows path in golangci-lint output must not be read as the file "C".
func TestGolintLineParsesAWindowsPath(t *testing.T) {
	m := golintLineRe.FindStringSubmatch(`C:\work\app\main.go:12:3: unused variable x`)
	if m == nil {
		t.Fatal("no match")
	}
	if m[1] != `C:\work\app\main.go` {
		t.Fatalf("file parsed as %q", m[1])
	}
	if m[2] != "12" || m[4] != "unused variable x" {
		t.Fatalf("line or message parsed wrong: %+v", m)
	}
	unix := golintLineRe.FindStringSubmatch("app/main.go:7:2: something: with colons")
	if unix == nil || unix[1] != "app/main.go" || unix[2] != "7" {
		t.Fatalf("unix path parsed wrong: %+v", unix)
	}
}

// Re-test findings (second pass): the first fixes were right on Linux and wrong on
// Windows, or fixed one of two paths.

// The nested rule must match when the relative path uses Windows separators.
func TestAuditRepoPackWindowsSeparator(t *testing.T) {
	rules := []string{"sub/private.txt", "docs/*.md", "build"}
	for _, rel := range []string{`sub\private.txt`, `docs\notes.md`, `build\out.bin`} {
		if !repoPackIgnored(rel, false, rules) {
			t.Fatalf("%s must be ignored", rel)
		}
	}
	if repoPackIgnored(`sub\other.txt`, false, rules) {
		t.Fatal("an unrelated file was ignored")
	}
}

// The structural python apply must keep CRLF, like the patch tool does.
func TestAuditPythonApplyRewritesCRLF(t *testing.T) {
	dir := t.TempDir()
	fWrite(t, dir, "a.py", "x = 1\r\nprint(x)\r\n")
	rep, err := StructRun(dir, "python", "print($A)", "log($A)", true, true, "native")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Applied == 0 {
		t.Fatalf("nothing was applied: %+v", rep)
	}
	b, err := os.ReadFile(filepath.Join(dir, "a.py"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	if !strings.Contains(got, "log(x)\r\n") {
		t.Fatalf("the edit did not land with CRLF: %q", got)
	}
	if strings.Count(got, "\r\n") != strings.Count(got, "\n") {
		t.Fatalf("line endings were mixed: %q", got)
	}
}

// Sheet order comes from the workbook, not from file names.
func TestDocTextUsesWorkbookOrder(t *testing.T) {
	dir := t.TempDir()
	xp := filepath.Join(dir, "o.xlsx")
	f, err := os.Create(xp)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("xl/workbook.xml")
	w.Write([]byte(`<workbook><sheets><sheet name="second" sheetId="2" r:id="rId2"/><sheet name="first" sheetId="1" r:id="rId1"/></sheets></workbook>`))
	wr, _ := zw.Create("xl/_rels/workbook.xml.rels")
	wr.Write([]byte(`<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Target="worksheets/sheet2.xml"/></Relationships>`))
	w1, _ := zw.Create("xl/worksheets/sheet1.xml")
	w1.Write([]byte(`<worksheet><sheetData><row r="1"><c r="A1"><v>1</v></c></row></sheetData></worksheet>`))
	w2, _ := zw.Create("xl/worksheets/sheet2.xml")
	w2.Write([]byte(`<worksheet><sheetData><row r="1"><c r="A1"><v>2</v></c></row></sheetData></worksheet>`))
	zw.Close()
	f.Close()
	text, _, err := docTextFromFile(xp)
	if err != nil {
		t.Fatal(err)
	}
	i2, i1 := strings.Index(text, "--- شيت 1 ---"), strings.Index(text, "--- شيت 2 ---")
	if i2 < 0 || i1 < 0 {
		t.Fatalf("sheets missing:\n%s", text)
	}
	firstBody := text[i2:i1]
	if !strings.Contains(firstBody, "2") {
		t.Fatalf("workbook order was ignored:\n%s", text)
	}
}

// The ast-grep version probe must not run inside the project: an old binary reads
// sgconfig.yml from its working directory.
func TestAuditAstGrepProbeRunsOutsideTheProject(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ENV-SKIP: the fake ast-grep here is a shell script")
	}
	proj := t.TempDir()
	fWrite(t, proj, "sgconfig.yml", "ruleDirs: []\n")
	bin := t.TempDir()
	script := "#!/bin/sh\ntouch probe-was-here\necho 'ast-grep 0.38.5'\n"
	if err := os.WriteFile(filepath.Join(bin, "ast-grep"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if ok, _ := astGrepSafe(proj); ok {
		t.Fatal("an old ast-grep was accepted")
	}
	if _, err := os.Stat(filepath.Join(proj, "probe-was-here")); err == nil {
		t.Fatal("the version probe ran inside the project directory")
	}
}
