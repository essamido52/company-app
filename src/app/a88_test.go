package app

// A88-A99: the twelve bugs found by the real browser check on main. UI fixes are
// verified by page-content greps (not a browser run); the backend ones by behavior.

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestNoModelsNamesTheRealCause(t *testing.T) {
	lim := noModelsFrom("all_limits_exhausted")
	acc := noModelsFrom("")
	if !errors.Is(lim, errNoModels) || !errors.Is(acc, errNoModels) {
		t.Fatal("both causes still count as no-models so the run keeps waiting")
	}
	if !strings.Contains(lim.Error(), "limit") || strings.Contains(lim.Error(), "مفيش حساب") {
		t.Fatalf("limits cause must say limits only: %s", lim)
	}
	if !strings.Contains(acc.Error(), "مفيش حساب") || strings.Contains(acc.Error(), "خلصت") {
		t.Fatalf("no-accounts cause must say accounts only: %s", acc)
	}
}

func TestA88ToA99UIFixes(t *testing.T) {
	s := uiIndex(t)
	uiWant(t, s,
		".mact{display:flex", // 2 buttons in one row, not floated over each other
		"SVG_PIN",            // 12 svg icon instead of emoji
		"style=\"width:100%\"><tr><th>الوظيفة", // 3 shortcuts table fits its card
		"desc[c]||c",            // 8 arabic names in conflict message
		"unicode-bidi:isolate",  // 9 latin isolated in kanban
		"norm(c.t).includes(q)", // 5 hamza folding in Ctrl+K
		"window._impMsg",        // 6 import status survives re-render
		"ids.forEach(id=>{const c=document.querySelector('.accsel[value=", // 7 selection kept
		"margin:2px 0\">${esc(m.why)}",                                    // 11 spacing in whats-missing
	)
	if strings.Contains(s, "لسه متبنوش") {
		t.Fatal("4: the stale 'not built' text must be gone")
	}
	if strings.Contains(s, "onclick=\"pinMsg(${i})\">📌") {
		t.Fatal("12: the emoji pin button must be gone")
	}
}

func TestQRAndTrayWiring(t *testing.T) {
	s := uiIndex(t)
	uiWant(t, s, "function qrMake(", "function qrSvg(", "lanQr()", "/api/d/lan", "صفحة الموبايل (QR)",
		"traySet(", "/api/tray", "أيقونة التراى والاختصار العام")
	if traySupported {
		return
	}
	if err := trayStart(func() {}, func() {}); err == nil || !strings.Contains(err.Error(), "ويندوز") {
		t.Fatalf("off Windows the tray must say it is not available: %v", err)
	}
}

// 190: the phone QR card used to point at /chat only. The status page is what a phone
// should open first, so the card now carries both links. The real proof that both QR
// images draw is the browser check F-A96b in scripts/browser-features.mjs; this keeps the
// wiring from regressing silently in a build that never opens a browser.
func TestQROffersChatAndStatusPages(t *testing.T) {
	s := uiIndex(t)
	uiWant(t, s, "['/chat','المحادثة مع الشركة']", "['/#dash','صفحة الحالة (الرئيسية)']")
	if strings.Contains(s, "const link=u+'/chat';el.innerHTML=") {
		t.Fatal("190: the QR card must cover the status page too, not only /chat")
	}
}

func TestTrayRefusesOffWindowsAndDoesNotSaveOn(t *testing.T) {
	if traySupported {
		t.Skip("ENV-SKIP: windows: the real icon is not created in tests")
	}
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	code, _ := a63Call(t, g, func(g *Gateway, m *http.ServeMux) { g.regAPI(m, "/api/tray", g.handleTray) }, "POST", "/api/tray", `{"enabled":true}`)
	if code != 400 {
		t.Fatalf("turning the tray on where it does not exist is a 400: %d", code)
	}
	if scTrayLoad(g).Enabled {
		t.Fatal("a refused tray must not be saved as on")
	}
}
