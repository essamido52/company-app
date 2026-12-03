package app

import (
	"encoding/hex"
	"sync"
	"testing"
)

// The master key is created lazily. Concurrent callers on a fresh data folder
// must all get the same key, never an empty one (regression for the
// intermittent "key not stored" failure in the full suite).
func TestMasterKeyConcurrentCreate(t *testing.T) {
	g := testGW(t)
	var wg sync.WaitGroup
	keys := make([][]byte, 40)
	errs := make([]error, 40)
	for i := range keys {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			keys[i], errs[i] = loadMasterKey(g.P)
		}(i)
	}
	wg.Wait()
	for i := range keys {
		if errs[i] != nil {
			t.Fatalf("caller %d: %v", i, errs[i])
		}
		if len(keys[i]) != 32 {
			t.Fatalf("caller %d got %d bytes", i, len(keys[i]))
		}
		if hex.EncodeToString(keys[i]) != hex.EncodeToString(keys[0]) {
			t.Fatalf("caller %d got a different key", i)
		}
	}
}
