package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeBundle builds a small bundle shaped like the real one, with the folder that made
// the field builds die: PySide6/plugins/generic.
func writeBundle(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range []string{
		"Zaynox.exe",
		"_internal/zaynox-backend.exe",
		"_internal/PySide6/plugins/generic/qtuiotouchplugin.dll",
		"_internal/PySide6/plugins/platforms/qwindows.dll",
	} {
		p := filepath.Join(dir, "Zaynox", filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x-"+f), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// The zip must use forward slashes and carry no directory entries: that is what makes it
// installable by every build already in the field.
func TestNativeZipShape(t *testing.T) {
	src := writeBundle(t)
	out := filepath.Join(t.TempDir(), "b.zip")
	sumPath := out + ".sha256"
	if err := run(filepath.Join(src, "Zaynox"), out, sumPath); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	if len(zr.File) != 4 {
		t.Fatalf("expected 4 entries, got %d", len(zr.File))
	}
	prev := ""
	for _, f := range zr.File {
		if strings.Contains(f.Name, `\`) {
			t.Fatalf("entry %q uses a backslash", f.Name)
		}
		if strings.HasSuffix(f.Name, "/") || f.FileInfo().IsDir() {
			t.Fatalf("entry %q is a directory entry", f.Name)
		}
		if !strings.HasPrefix(f.Name, "Zaynox/") {
			t.Fatalf("entry %q lost the top folder", f.Name)
		}
		if f.Name <= prev {
			t.Fatalf("entries are not sorted: %q after %q", f.Name, prev)
		}
		prev = f.Name
	}
	b, err := os.ReadFile(sumPath)
	if err != nil || len(strings.TrimSpace(string(b))) != 64 {
		t.Fatalf("the .sha256 file must hold a bare sha256: %q %v", string(b), err)
	}
}

// oldExtractor is the extraction code that shipped in the builds already installed in the
// field: it only recognises a trailing "/" as a directory, so a "plugins\" entry becomes an
// empty FILE, it ignores the mkdir error, and the first file under that folder fails. This
// is the failure the owner hit on his machine.
func oldExtractor(zb []byte, dest string) error {
	zr, err := zip.NewReader(bytes.NewReader(zb), int64(len(zb)))
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, `\`, "/")
		dst := filepath.Join(dest, filepath.FromSlash(name))
		if f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/") {
			os.MkdirAll(dst, 0o755)
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		data := make([]byte, f.UncompressedSize64)
		rc.Read(data)
		rc.Close()
		os.MkdirAll(filepath.Dir(dst), 0o755) // error ignored, exactly like the old code
		if err := os.WriteFile(dst, data, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// compressArchiveZip is the shape the workflow used to publish: backslashes plus a
// directory entry per folder.
func compressArchiveZip(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte("x"))
	}
	add(`Zaynox\Zaynox.exe`)
	add(`Zaynox\_internal\PySide6\plugins\`)
	add(`Zaynox\_internal\PySide6\plugins\generic\qtuiotouchplugin.dll`)
	zw.Close()
	return buf.Bytes()
}

// The property that matters: a build already in the field (whose extractor is oldExtractor)
// can install a nativezip bundle, and cannot install a Compress-Archive one.
func TestNativeZipInstallsWithTheOldExtractor(t *testing.T) {
	src := writeBundle(t)
	out := filepath.Join(t.TempDir(), "b.zip")
	if err := run(filepath.Join(src, "Zaynox"), out, ""); err != nil {
		t.Fatal(err)
	}
	good, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := oldExtractor(good, t.TempDir()); err != nil {
		t.Fatalf("the old extractor must install a nativezip bundle: %v", err)
	}
	if err := oldExtractor(compressArchiveZip(t), t.TempDir()); err == nil {
		t.Fatal("the old extractor must fail on the Compress-Archive shape (that is the bug being fixed)")
	}
}
