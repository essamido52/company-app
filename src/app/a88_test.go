package app

// A88-A99: the twelve bugs found by the real browser check on main. UI fixes are
// verified by page-content greps (not a browser run); the backend ones by behavior.

import (
	"errors"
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
