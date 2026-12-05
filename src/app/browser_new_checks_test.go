package app

// The browser checks are the real proof for a few items, but the matrix only reads Go
// test names. This test keeps the browser checks themselves from being deleted or
// renamed: if one disappears, the requirement that points at it fails here.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBrowserChecksForNewItemsExist(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "scripts", "browser-features.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{
		"F-A96b-qr-covers-chat-and-status",            // 190
		"F-173-quick-ask-key-follows-the-map",         // 173
		"F-27-token-cap-card",                         // 27
		"F-47-source-check-shows-live-and-dead",       // 47
		"F-131-plan-percentage-line",                  // 131
		"F-122-hallucination-check-button",            // 122
		"F-167-productivity-panel",                    // 167
		"F-57-preview-device-frames-and-live-refresh", // 57
		"F-100-auto-build-panel",                      // 100
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("the browser check %q is gone; the item it proves is no longer verified", want)
		}
	}
}
