//go:build windows

package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Diagnostic: does a handle on app.db survive Close? It opens the store the way a
// test does, closes it the way the helper does, then tries to delete app.db and
// prints the exact error and every goroutine that mentions sqlite or the store.
func TestWindowsStoreHandleReleasedOnClose(t *testing.T) {
	root := t.TempDir()
	m, err := OpenMemory(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.DB.Exec(`INSERT INTO lessons(ts,cause) VALUES('x','y')`); err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	db := filepath.Join(root, "data", "app.db")
	var rmErr error
	for i := 0; i < 20; i++ {
		if rmErr = os.Remove(db); rmErr == nil || os.IsNotExist(rmErr) {
			rmErr = nil
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if rmErr != nil {
		buf := make([]byte, 1<<20)
		n := runtime.Stack(buf, true)
		var keep []string
		for _, gr := range strings.Split(string(buf[:n]), "\n\n") {
			if strings.Contains(gr, "sqlite") || strings.Contains(gr, "OpenMemory") || strings.Contains(gr, "database/sql") {
				keep = append(keep, gr)
			}
		}
		t.Fatalf("app.db still locked after Close: %v\nsurviving goroutines (%d):\n%s", rmErr, len(keep), strings.Join(keep, "\n\n"))
	}
	t.Logf("app.db removed after Close: no handle survived")
}

// Same check through a real gateway: Gateway.Close must release the store it opened.
func TestWindowsGatewayHandleReleasedOnClose(t *testing.T) {
	root := t.TempDir()
	g, err := newGateway(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := os.Remove(filepath.Join(root, "data", "app.db")); err != nil && !os.IsNotExist(err) {
		t.Fatalf("app.db still locked after Gateway.Close: %v", err)
	}
}
