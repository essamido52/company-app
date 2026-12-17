package app

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func z123Project(t *testing.T) (string, []srcFile) {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module demo\n\ngo 1.21\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "main_test.go"), []byte("package main\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) {}\n"), 0o644)
	files := []srcFile{
		{Rel: "main.go", Ext: ".go"},
		{Rel: "main_test.go", Ext: ".go", IsTest: true},
	}
	return dir, files
}

// z123NoPath empties PATH and points the program's tool folder at an empty place, so only
// a copy the program installed itself could run. It restores both on cleanup.
func z123NoPath(t *testing.T) {
	t.Helper()
	oldPath, had := os.LookupEnv("PATH")
	oldTool := ToolsRootNow()
	os.Setenv("PATH", t.TempDir())
	SetToolsRoot(t.TempDir())
	t.Cleanup(func() {
		if had {
			os.Setenv("PATH", oldPath)
		} else {
			os.Unsetenv("PATH")
		}
		toolsRoot.Store(oldTool) // z252: رجّع الحالة القديمة (فاضي = مفيش أدوات)
	})
}

// fakeArchive builds an archive shaped like the official one, holding a go that succeeds.
func fakeArchive(t *testing.T) []byte {
	t.Helper()
	body := []byte("#!/bin/sh\nexit 0\n")
	pad := make([]byte, fakePad)
	if strings.HasSuffix(goArchiveName(), ".zip") {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		h := &zip.FileHeader{Name: "go/bin/go", Method: zip.Deflate}
		h.SetMode(0o755)
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(body)
		pf, _ := zw.Create("go/PADDING")
		pf.Write(pad)
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "go/bin/go", Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	tw.Write(body)
	if fakePad > 0 {
		tw.WriteHeader(&tar.Header{Name: "go/PADDING", Mode: 0o644, Size: int64(len(pad)), Typeflag: tar.TypeReg})
		tw.Write(pad)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// fakeGoToolchain serves the official release list and the archive over a local server.
func fakeGoToolchain(t *testing.T) *httptest.Server {
	t.Helper()
	arch := fakeArchive(t)
	sum := sha256.Sum256(arch)
	name := goArchiveName()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/dl/" || r.URL.Path == "/dl":
			fmt.Fprintf(w, `[{"version":"go%s","stable":true,"files":[{"filename":%q,"os":%q,"arch":%q,"kind":"archive","sha256":%q}]}]`,
				goToolVersion, name, runtime.GOOS, runtime.GOARCH, hex.EncodeToString(sum[:]))
		case r.URL.Path == "/dl/"+name:
			w.Header().Set("Content-Length", fmt.Sprint(len(arch)))
			if fakePause > 0 {
				half := len(arch) / 2
				w.Write(arch[:half])
				w.(http.Flusher).Flush()
				time.Sleep(fakePause)
				w.Write(arch[half:])
				return
			}
			w.Write(arch)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// (أ) من غير go في الـPATH: البناء والاختبارات Applicable=true وPassed=false، فيه finding
// بيسّمّي go، ومفيش ولا واحد منهم في PassedIDs، والقبول مرفوض برسالة بتسمّي الأداة.
func TestZ123MissingGoRefusesAcceptance(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ENV-SKIP: PATH swap is unix-only")
	}
	dir, files := z123Project(t)
	z123NoPath(t)

	b := gateBuild(dir, files)
	tt := gateTests(dir, files)
	for _, g := range []GateResult{b, tt} {
		if !g.Applicable {
			t.Fatalf("%s: الأداة ناقصة ولازم Applicable=true، طلع false", g.ID)
		}
		if g.Passed {
			t.Fatalf("%s: الأداة ناقصة ولازم Passed=false", g.ID)
		}
		found := false
		for _, f := range g.Findings {
			if strings.Contains(f.Msg, "go") {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: مفيش finding بيسّمّي go: %+v", g.ID, g.Findings)
		}
	}
	for _, id := range PassedIDs([]GateResult{b, tt}) {
		if id == "build" || id == "tests" {
			t.Fatalf("%s اتحسب ناجح من غير أداة تحقق", id)
		}
	}
	err := VerifyRequiredGates(dir, []GateResult{b, tt})
	if err == nil {
		t.Fatal("القبول اتفتح من غير أداة تحقق")
	}
	if !strings.Contains(err.Error(), "go") {
		t.Fatalf("رسالة الرفض مابتسمّيش الأداة الناقصة: %s", err.Error())
	}
}

// (ب) بعد التنزيل: النسخة اللي البرنامج نزّلها هي اللي بتشتغل، والبناء والاختبارات بيعدّوا
// فعلًا، والقبول بيفتح بعدهم بس.
func TestZ123InstalledGoIsUsedThenAcceptance(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ENV-SKIP: PATH swap is unix-only")
	}
	dir, files := z123Project(t)
	z123NoPath(t)

	// before the install the same project is refused
	before := []GateResult{gateBuild(dir, files), gateTests(dir, files)}
	if err := VerifyRequiredGates(dir, before); err == nil {
		t.Fatal("القبول اتفتح قبل التنزيل")
	}

	oldBase := toolchainBase
	toolchainBase = fakeGoToolchain(t).URL
	defer func() { toolchainBase = oldBase }()

	p, err := InstallGo(ToolsRootNow(), nil)
	if err != nil {
		t.Fatalf("تنزيل الأداة فشل: %v", err)
	}
	if p == "" {
		t.Fatal("التنزيل رجع مسار فاضي")
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("الملف التنفيذي مش موجود بعد التنزيل: %v", err)
	}
	got, ok := toolPath("go")
	if !ok || got != p {
		t.Fatalf("البرنامج مش بيستخدم نسخته: ok=%v path=%q want=%q", ok, got, p)
	}

	b := gateBuild(dir, files)
	tt := gateTests(dir, files)
	if !b.Applicable || !b.Passed {
		t.Fatalf("البناء مش ناجح بعد التنزيل: %+v", b)
	}
	if !tt.Applicable || !tt.Passed {
		t.Fatalf("الاختبارات مش ناجحة بعد التنزيل: %+v", tt)
	}
	if err := VerifyRequiredGates(dir, []GateResult{b, tt}); err != nil {
		t.Fatalf("القبول اتقفل بعد التنزيل: %v", err)
	}
	ids := PassedIDs([]GateResult{b, tt})
	seen := map[string]bool{}
	for _, id := range ids {
		seen[id] = true
	}
	if !seen["build"] || !seen["tests"] {
		t.Fatalf("PassedIDs ناقصة بعد التنزيل: %v", ids)
	}
}
