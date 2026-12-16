package app

// 173: "a global shortcut for a quick question". The shortcut needs one path the operating
// system can call: an outside trigger posts to /api/quickask/open, the page picks the
// request up once and opens the box. The native window's hotkey and the tray use the same
// route, so the key binding is an adapter over behaviour this tree can test.

import (
	"encoding/json"
	"net/http/httptest"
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
	native := readRepoText(t, "..", "..", "native", "zaynox_native.py")
	if !strings.Contains(native, "/api/quickask/open") {
		t.Fatal("173: the native window's quick-ask shortcut must use the same trigger")
	}
}

// 173: the shortcut has to work from any program, not only inside Zaynox. On Windows that
// means a real system-wide registration (RegisterHotKey) that is released when the window
// closes; on any other system the window says so plainly instead of offering a key that
// does nothing. The in-app Ctrl+J stays, because Ctrl+J belongs to other programs too.
func TestTheNativeWindowRegistersASystemWideShortcutOnWindows(t *testing.T) {
	src := readRepoText(t, "..", "..", "native", "zaynox_native.py")
	start := strings.Index(src, "class GlobalHotkey")
	if start < 0 {
		t.Fatalf("173: there is no system-wide hotkey; a key that only works inside the program is half of what was promised")
	}
	end := strings.Index(src[start:], "\nclass BackendStarter")
	if end < 0 {
		t.Fatalf("cannot read the hotkey class")
	}
	cls := src[start : start+end]
	for _, want := range []string{
		"RegisterHotKey",                   // the system-wide registration itself
		"UnregisterHotKey",                 // and it lets go of the key when the program closes
		"WM_HOTKEY",                        // the message the system sends when the key is pressed
		"sys.platform.startswith(\"win\")", // Windows only, said out loud
		"pressed.emit()",                   // and it reaches the same quick-ask path as Ctrl+J
	} {
		if !strings.Contains(cls, want) {
			t.Errorf("173: the system-wide shortcut must use %s", want)
		}
	}
	if !strings.Contains(cls, "available = False") || !strings.Contains(cls, "self.note") {
		t.Errorf("173: when the key cannot be registered the window must say so, not pretend")
	}
	// z265: السلوك مش النص الحرفي: الاختصار العام لازم ينادي quick_ask بمصدر hotkey،
	// مهما كان شكل الربط (lambda أو دالة وسيطة).
	info := nativeQuickAsk(t)
	var hotkeySource bool
	for _, c := range info.Connects {
		if strings.Contains(c.Receiver, "hotkey") && c.Arg == "hotkey" {
			hotkeySource = true
		}
	}
	if !hotkeySource {
		t.Errorf("173: الاختصار العام لازم ينادي quick_ask بمصدر hotkey؛ اللي لقيناه: %+v", info.Connects)
	}
}
