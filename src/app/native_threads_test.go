package app

import (
	"strings"
	"testing"
)

// الخيط: أي لمس للواجهة من خيط غير خيط الواجهة بيوقّع النافذة على ويندوز
// (QObject::setParent: Cannot set parent, new parent is in a different thread
// ثم exit 139). الاختبار بيمسك الاتنين: مسار الفشل بيرجع بالإشارة، وجسم أي
// دالة بتشتغل في خيط مفيهوش setText/addWidget/setParent من غير singleShot.
func TestNoWidgetTouchedFromAWorkerThread(t *testing.T) {
	src := nativeSrc(t)

	for _, want := range []string{
		"apiError = Signal(str)",
		"self.apiError.connect(self.on_api_error)",
		"API_ERROR_HANDLER = self.apiError.emit",
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("فشل النداء لازم يرجع لخيط الواجهة بالإشارة، ناقص %q", want)
		}
	}
	if strings.Contains(src, "API_ERROR_HANDLER = self.on_api_error") {
		t.Fatal("معالج الفشل بيتنفذ على خيط العامل: لازم apiError.emit")
	}

	lines := strings.Split(src, "\n")
	bad := []string{".setText(", ".addWidget(", ".setParent(", ".setVisible(", ".setStyleSheet("}
	starts := []string{"def work(", "def _rec_send(", "def _run("}
	checked := 0
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		isStart := false
		for _, st := range starts {
			if strings.HasPrefix(trimmed, st) {
				isStart = true
				break
			}
		}
		if !isStart {
			continue
		}
		checked++
		indent := len(line) - len(trimmed)
		for j := i + 1; j < len(lines); j++ {
			l := lines[j]
			body := strings.TrimLeft(l, " \t")
			if body == "" {
				continue
			}
			if len(l)-len(body) <= indent {
				break // خلص جسم الدالة
			}
			if strings.Contains(l, "singleShot") {
				continue
			}
			for _, b := range bad {
				if strings.Contains(l, b) {
					t.Fatalf("سطر %d: لمس واجهة من خيط عامل (%s): %s", j+1, b, strings.TrimSpace(l))
				}
			}
		}
	}
	if checked < 5 {
		t.Fatalf("عدد دوال الخيوط اللي اتفحصت قليل: %d", checked)
	}
}
