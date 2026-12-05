package app

// 173: the desktop shell has no system-wide hotkey yet. What it does have is an
// application-wide shortcut that raises the window and puts the cursor in the chat
// box. The real key delivery was checked by running the shell offscreen; this keeps
// the wiring from disappearing in a build that never starts the GUI.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeQuickAskShortcutWiring(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "native", "zaynox_native.py"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{
		"QKeySequence, QShortcut",
		`QShortcut(QKeySequence("Ctrl+J"), self)`,
		"setContext(Qt.ApplicationShortcut)",
		"self.quickSc.activated.connect(self.quick_ask)",
		"def quick_ask(self):",
		"self.goto(\"chat\")",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("173: the native quick-ask shortcut is missing %q", want)
		}
	}
}
