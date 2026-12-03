package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStreamD_DataSize(t *testing.T) {
	for n, want := range map[int64]string{0: "0 B", 1023: "1023 B", 2048: "2.0 KB", 5 << 20: "5.0 MB"} {
		if got := sdHuman(n); got != want {
			t.Errorf("%d: %q", n, got)
		}
	}
	g := sdTestGW(t)
	data := g.P.Data()
	sdWriteFile(t, data, "logs/gateway-2020-01-01.jsonl", strings.Repeat("x", 3000))
	old := time.Now().Add(-30 * 24 * time.Hour)
	os.Chtimes(filepath.Join(data, "logs", "gateway-2020-01-01.jsonl"), old, old)
	sdWriteFile(t, data, "logs/gateway-new.jsonl", "y")
	sdWriteFile(t, data, "big.bin", strings.Repeat("z", 10000))
	rows, total := sdDataSizes(data)
	if total != 13001 || rows[0].Name != "big.bin" || rows[1].Name != "logs" {
		t.Fatalf("%d %+v", total, rows)
	}
	tips := sdCleanupTips(data, time.Now())
	if len(tips) != 1 || !strings.Contains(tips[0], "1 ملف") {
		t.Fatalf("%v", tips)
	}
	_, o := sdDo(t, sdMux(g), "GET", "/api/d/data-size", nil)
	if o["deletes_anything"] != false {
		t.Fatal("must not delete")
	}
	if _, err := os.Stat(filepath.Join(data, "logs", "gateway-2020-01-01.jsonl")); err != nil {
		t.Fatal("suggestion endpoint removed a file")
	}
}
