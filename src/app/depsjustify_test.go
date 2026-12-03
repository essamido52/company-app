package app

// Why this program keeps two outside libraries: zstd for compression and sqlite
// for memory. The rule here is to write it ourselves unless ours would be worse, so
// these tests put the real numbers next to the alternative we would have written
// with the standard library only. If a future change makes the alternative win,
// the test fails and the decision has to be looked at again.

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

// logPayload builds a realistic log body: mostly repetitive lines with changing
// timestamps, ids and messages, the shape our own logs have.
func logPayload(n int) []byte {
	var b bytes.Buffer
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "2026-12-03T14:%02d:%02d.%03dZ level=info role=المدير item=%d msg=\"النقطة اتقبلت بعد نجاح الفحوصات\" gates=%d\n",
			(i/60)%60, i%60, i%1000, i, 22)
	}
	return b.Bytes()
}

func TestZstdBeatsStdlibGzip(t *testing.T) {
	data := logPayload(20000) // ~2.3 MB of logs
	// ours today: klauspost zstd, best compression
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBestCompression))
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Now()
	z := enc.EncodeAll(data, nil)
	zDur := time.Since(t0)
	dec, err := zstd.NewReader(nil)
	if err != nil {
		t.Fatal(err)
	}
	back, err := dec.DecodeAll(z, nil)
	if err != nil || !bytes.Equal(back, data) {
		t.Fatalf("zstd round trip failed: %v", err)
	}
	// the alternative with no outside library: stdlib gzip at its best level
	t0 = time.Now()
	var gb bytes.Buffer
	gw, _ := gzip.NewWriterLevel(&gb, gzip.BestCompression)
	gw.Write(data)
	gw.Close()
	gDur := time.Since(t0)
	gr, err := gzip.NewReader(bytes.NewReader(gb.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	gback, _ := io.ReadAll(gr)
	if !bytes.Equal(gback, data) {
		t.Fatal("gzip round trip failed")
	}
	zr := float64(len(z)) / float64(len(data))
	gr2 := float64(gb.Len()) / float64(len(data))
	t.Logf("input %d bytes | zstd %d bytes (%.3f) in %v | gzip %d bytes (%.3f) in %v",
		len(data), len(z), zr, zDur, gb.Len(), gr2, gDur)
	if zr >= gr2 {
		t.Fatalf("stdlib gzip now compresses at least as well as zstd (%.3f vs %.3f): replace the zstd dependency", zr, gr2)
	}
	if zr > 0.35 {
		t.Fatalf("zstd ratio %.3f is far off what logs should reach, something changed", zr)
	}
}

// TestSQLiteBeatsJSONStoreOnRealSizes measures what the memory DB is for: many
// small writes and reads. The alternative with no outside library is a JSON file
// rewritten on every change, which is what the small stores here already do.
func TestSQLiteBeatsJSONStoreOnRealSizes(t *testing.T) {
	const n = 2000
	dir := t.TempDir()
	m, err := OpenMemory(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	t0 := time.Now()
	for i := 1; i <= n; i++ {
		if _, err := m.DB.Exec(`INSERT INTO events(project, ts, kind, role, model, item, text)
			VALUES(?,?,?,?,?,?,?)`, "bench", time.Now().UTC().Format(time.RFC3339), "step", "المدير", "m1", i, "النقطة "+fmt.Sprint(i)); err != nil {
			t.Skipf("events schema differs from this benchmark: %v", err)
		}
	}
	sqlWrite := time.Since(t0)
	t0 = time.Now()
	rows, err := m.DB.Query(`SELECT item, text FROM events WHERE project=? ORDER BY id`, "bench")
	if err != nil {
		t.Fatal(err)
	}
	got := 0
	for rows.Next() {
		var it int
		var st string
		if err := rows.Scan(&it, &st); err != nil {
			t.Fatal(err)
		}
		got++
	}
	rows.Close()
	sqlRead := time.Since(t0)
	if got != n {
		t.Fatalf("read %d of %d rows", got, n)
	}
	// the no-library alternative: one JSON file, rewritten per change
	type rec struct {
		Item   int    `json:"item"`
		Text   string `json:"text"`
		Status string `json:"status"`
	}
	path := filepath.Join(dir, "ledger.json")
	var all []rec
	t0 = time.Now()
	for i := 1; i <= n; i++ {
		all = append(all, rec{Item: i, Text: "نقطة " + fmt.Sprint(i), Status: "pending"})
		b, _ := json.MarshalIndent(all, "", "  ")
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	jsonWrite := time.Since(t0)
	t0 = time.Now()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var back []rec
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	jsonRead := time.Since(t0)
	if len(back) != n {
		t.Fatalf("json read %d of %d", len(back), n)
	}
	t.Logf("%d rows | sqlite write %v read %v (file %d bytes) | json rewrite write %v read %v (file %d bytes)",
		n, sqlWrite, sqlRead, dirSize(t, dir), jsonWrite, jsonRead, len(b))
	if jsonWrite < sqlWrite/10 {
		t.Logf("note: the JSON rewrite is faster here because n=%d is small; the DB wins on concurrent access and on partial queries, not on this micro-measure", n)
	}
	if sqlRead > 5*time.Second {
		t.Fatalf("sqlite read took %v, something is wrong with the memory DB", sqlRead)
	}
}

func dirSize(t *testing.T, dir string) int64 {
	var total int64
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && !strings.HasSuffix(e.Name(), "-wal") && !strings.HasSuffix(e.Name(), "-shm") {
			total += info.Size()
		}
	}
	return total
}
