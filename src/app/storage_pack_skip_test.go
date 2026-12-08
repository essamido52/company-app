package app

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A log bigger than the verify-in-memory limit used to be read, compressed, decompressed and then
// fail the hash check (the decoder's memory cap), so the button burned seconds and packed nothing,
// silently. It must now be skipped before anything is read, and the pass must say it did.
func TestPackSkipsAFileTooBigToVerify(t *testing.T) {
	g := testGW(t)
	if err := os.MkdirAll(g.P.Logs(), 0o755); err != nil {
		t.Fatal(err)
	}
	big := filepath.Join(g.P.Logs(), "huge.log")
	size := int64(maxPackBytes + (1 << 20))
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(big, old, old); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	rep := g.PackOld(time.Hour)
	took := time.Since(start)
	if took > 2*time.Second {
		t.Fatalf("skipping a file over the limit took %v: it was read and compressed", took)
	}
	if rep.Skipped != 1 || rep.SkippedBytes != size {
		t.Fatalf("skipped %d files %d bytes, want 1 file %d bytes", rep.Skipped, rep.SkippedBytes, size)
	}
	if rep.Files != 0 {
		t.Fatalf("packed %d files, want 0", rep.Files)
	}
	if len(rep.Errors) != 0 {
		t.Fatalf("a skipped file must not be an error: %v", rep.Errors)
	}
	if rep.MaxFileBytes != maxPackBytes {
		t.Fatalf("report says the limit is %d, want %d", rep.MaxFileBytes, maxPackBytes)
	}
	if _, err := os.Stat(big); err != nil {
		t.Fatalf("the skipped file must stay exactly where it is: %v", err)
	}
	if _, err := os.Stat(big + zstExt); !os.IsNotExist(err) {
		t.Fatal("a skipped file must not leave a .zst behind")
	}
}

// PackFile itself must refuse, not only the pass that walks the folders.
func TestPackFileRefusesAnOversizedFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "huge.log")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(int64(maxPackBytes + 1)); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := PackFile(p); err != ErrTooBigToPack {
		t.Fatalf("PackFile on an oversized file: %v, want ErrTooBigToPack", err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("the file must be untouched: %v", err)
	}
}

// The window can only tell the truth if the endpoint carries the skipped count and the limit.
func TestStorePackEndpointReportsWhatItSkipped(t *testing.T) {
	g := testGW(t)
	if err := os.MkdirAll(g.P.Logs(), 0o755); err != nil {
		t.Fatal(err)
	}
	big := filepath.Join(g.P.Logs(), "huge.log")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(int64(maxPackBytes + (4 << 20))); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(big, old, old); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, localReq("POST", "http://127.0.0.1/api/store/pack", nil))
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	var got struct {
		Packed   int      `json:"packed_files"`
		Skipped  int      `json:"skipped_files"`
		SkippedB int64    `json:"skipped_bytes"`
		MaxFile  int64    `json:"max_file_bytes"`
		Errs     []string `json:"errors"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("bad json %q: %v", w.Body.String(), err)
	}
	if got.Skipped != 1 || got.SkippedB != int64(maxPackBytes+(4<<20)) || got.MaxFile != maxPackBytes || got.Packed != 0 {
		t.Fatalf("endpoint said packed=%d skipped=%d skipped_bytes=%d max=%d", got.Packed, got.Skipped, got.SkippedB, got.MaxFile)
	}
	if got.Errs == nil {
		t.Fatal("errors must be an empty list, not null")
	}
}
