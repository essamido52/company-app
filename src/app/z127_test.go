package app

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// z127 (D03): الرد بيظهر جزء جزء مش مرة واحدة، والنص كامل مايضيعش.
func TestZ127ChatStreamsInParts(t *testing.T) {
	text := strings.Repeat("كلمة ", 40)
	rec := httptest.NewRecorder()
	streamChunks(rec, text)
	body := rec.Body.String()
	if n := strings.Count(body, "event: content_block_delta"); n < 3 {
		t.Fatalf("الرد اتقسم %d جزء بس، لازم أجزاء كتير: %q", n, body)
	}
	var got strings.Builder
	for _, line := range strings.Split(body, "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var ev struct {
			Delta struct {
				Text string `json:"text"`
			} `json:"delta"`
		}
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err != nil {
			t.Fatalf("حدث مش مفهوم: %v", err)
		}
		got.WriteString(ev.Delta.Text)
	}
	if got.String() != text {
		t.Fatalf("النص اللي وصل مش هو النص: %q", got.String())
	}
}

// z127 (1-3): نقطة في الخطة معيار قبولها توثيق بس لازم تتدمج في نقطة كود،
// عشان التشغيل مايوقفش عند نقطة مستحيلة.
func TestZ127DocOnlyPlanItemIsMerged(t *testing.T) {
	g, _ := engGW(t, buildLLM(nil))
	md := "# المرحلة 1\n" +
		"1. اعتماد مكتبة برمجية بدالة Add فقط، دون واجهة استخدام. معيار القبول: توثيق هذا الاختيار في ملف README.md دون إضافة متطلبات غير مذكورة.\n" +
		"2. دالة Add في calc.go مع اختبار يقبل Add(2,3)=5. معيار القبول: go build وgo test يعدّوا.\n"
	added, _, _, err := g.Mem.ImportPlan("pd", md)
	if err != nil {
		t.Fatal(err)
	}
	if added != 1 {
		t.Fatalf("لازم نقطة واحدة بعد الدمج، طلع %d", added)
	}
	var text string
	if err := g.Mem.DB.QueryRow(`SELECT text FROM plan_items WHERE project='pd' AND num=1`).Scan(&text); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "calc.go") || !strings.Contains(text, "توثيق") {
		t.Fatalf("النقطة المفروض فيها الكود والقرار مع بعض: %q", text)
	}
}
