package app

// 184: a small window that stays above every other program. The window is the native shell's
// job (Qt's WindowStaysOnTopHint), and the question it sends has to take the same path as the
// page's quick ask, so what the small window answers is what the app answers.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheMiniWindowStaysAboveOtherProgramsAndAsksTheSameWay(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "native", "zaynox_native.py"))
	if err != nil {
		t.Fatalf("the native window is part of this item: %v", err)
	}
	src := string(b)
	start := strings.Index(src, "class MiniWindow")
	if start < 0 {
		t.Fatalf("184: مفيش نافذة مصغرة")
	}
	end := strings.Index(src[start:], "\nclass BackendStarter")
	if end < 0 {
		t.Fatalf("مش قادر أقرا كلاس النافذة المصغرة")
	}
	cls := src[start : start+end]
	for _, want := range []string{"WindowStaysOnTopHint", "FramelessWindowHint", "Qt.Tool", "def toggle", "def _send"} {
		if !strings.Contains(cls, want) {
			t.Errorf("184: النافذة المصغرة ناقصة %s", want)
		}
	}
	if !strings.Contains(src, "self.miniSc.activated.connect(self.mini.toggle)") {
		t.Errorf("184: مفيش اختصار بيفتح النافذة المصغرة")
	}
	if !strings.Contains(src, "def quick_ask_from_mini") || !strings.Contains(src, "/api/quick-ask") {
		t.Errorf("184: السؤال من النافذة المصغرة لازم يمشي على نفس مسار السؤال السريع")
	}
	page := uiIndex(t)
	if !strings.Contains(page, "/api/quick-ask") {
		t.Errorf("الصفحة نفسها بتسأل على /api/quick-ask، والنافذة لازم تستخدم نفس المسار")
	}
}
