package app

// 173: "a global shortcut for a quick question". The shortcut needs one path the operating
// system can call: an outside trigger posts to /api/quickask/open, the page picks the
// request up once and opens the box. The native window's hotkey and the tray use the same
// route, so the key binding is an adapter over behaviour this tree can test.

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func pendingOpen(t *testing.T, g *Gateway) bool {
	t.Helper()
	r := localReq("GET", "http://127.0.0.1/api/quickask/pending", nil)
	r.Header.Set("X-Owner-Token", g.ownerToken)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("pending failed: %d %s", w.Code, w.Body.String())
	}
	var out struct {
		Open bool `json:"open"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("bad response: %v", err)
	}
	return out.Open
}

func TestQuickAskOpensFromOutsideThePageOnce(t *testing.T) {
	g := testGW(t)
	quickAskPending.Store(false)
	if pendingOpen(t, g) {
		t.Fatal("nothing asked for the box yet")
	}
	if w := call(g, "/api/quickask/open", map[string]any{}); w.Code != 200 {
		t.Fatalf("the outside trigger must be accepted: %d %s", w.Code, w.Body.String())
	}
	if !pendingOpen(t, g) {
		t.Fatal("the trigger must reach the page")
	}
	if pendingOpen(t, g) {
		t.Fatal("one trigger opens the box once, the page must not get it twice")
	}
}

func TestQuickAskOpenOnlyAcceptsAPost(t *testing.T) {
	g := testGW(t)
	quickAskPending.Store(false)
	r := localReq("GET", "http://127.0.0.1/api/quickask/open", nil)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 405 {
		t.Fatalf("only a trigger is a trigger: GET must be refused, got %d", w.Code)
	}
	if pendingOpen(t, g) {
		t.Fatal("a GET must not open anything")
	}
}

func TestThePageAndTheNativeWindowUseTheSameTrigger(t *testing.T) {
	ui := uiIndex(t)
	if !strings.Contains(ui, "/api/quickask/pending") {
		t.Fatal("173: the page must pick up the outside trigger")
	}
	native, err := os.ReadFile(filepath.Join("..", "..", "native", "zaynox_native.py"))
	if err != nil {
		t.Fatalf("the native window is part of this item: %v", err)
	}
	if !strings.Contains(string(native), "/api/quickask/open") {
		t.Fatal("173: the native window's quick-ask shortcut must use the same trigger")
	}
}
