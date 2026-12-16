package app

// 173: the desktop shell has no system-wide hotkey yet. What it does have is an
// application-wide shortcut that raises the window and puts the cursor in the chat
// box. The real key delivery was checked by running the shell offscreen; this keeps
// the wiring from disappearing in a build that never starts the GUI.

import (
	"strings"
	"testing"
)

func TestNativeQuickAskShortcutWiring(t *testing.T) {
	// z265: بنقيس السلوك مش النص الحرفي — الدالة موجودة وقابلة للنداء بمصدر،
	// والمصدر بيتسجل، والاختصار الداخلي بيناديها بالمصدر الافتراضي، والعام بـhotkey.
	info := nativeQuickAsk(t)
	if !info.Found {
		t.Fatalf("173: مفيش دالة quick_ask في الواجهة")
	}
	if info.Class != "MainWindow" {
		t.Errorf("173: quick_ask لازم تكون على MainWindow، طلعت على %q", info.Class)
	}
	hasSource := false
	for _, a := range info.Args {
		if a == "source" {
			hasSource = true
		}
	}
	if !hasSource {
		t.Fatalf("173: quick_ask لازم تقبل مصدر (source)؛ البارامترات: %v", info.Args)
	}
	uiDefault := false
	for _, d := range info.Defaults {
		if d == "ui" {
			uiDefault = true
		}
	}
	if !uiDefault {
		t.Errorf("173: المصدر الافتراضي لازم يكون ui؛ الافتراضيات: %v", info.Defaults)
	}
	if !info.LogsSource {
		t.Errorf("173: quick_ask لازم تسجل المصدر في اللوج (عشان تست ويندوز يثبت إن النداء جه من الاختصار)")
	}
	if !info.GotoChat {
		t.Errorf("173: quick_ask لازم تفتح صفحة الشات")
	}
	keyOK := false
	for _, k := range info.KeySeqs {
		if k == "Ctrl+J" {
			keyOK = true
		}
	}
	if !keyOK {
		t.Errorf("173: الاختصار الداخلي لازم يفضل Ctrl+J؛ اللي لقيناه: %v", info.KeySeqs)
	}
	inApp, global := false, false
	for _, c := range info.Connects {
		if strings.Contains(c.Receiver, "quickSc") && c.Arg == "" {
			inApp = true
		}
		if strings.Contains(c.Receiver, "hotkey") && c.Arg == "hotkey" {
			global = true
		}
	}
	if !inApp {
		t.Errorf("173: الاختصار الداخلي لازم ينادي quick_ask؛ اللي لقيناه: %+v", info.Connects)
	}
	if !global {
		t.Errorf("173: الاختصار العام لازم ينادي quick_ask بمصدر hotkey؛ اللي لقيناه: %+v", info.Connects)
	}
}
