// الشات لازم يبان إنه شغال: النافذة الأصلية ما تتجمدش، والطلب ما يتحسبش مرتين،
// والرسالة الواحدة ما تقراش المشروع كله من الأول. الاختبارات دي بتحرس التلاتة.

package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The native window used to call /api/chat/send on its own UI thread, so the whole window
// froze until the model answered (up to 300s). The send has to happen on a worker thread and
// come back through a signal.
func TestTheNativeChatDoesNotFreezeTheWindow(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "native", "zaynox_native.py"))
	if err != nil {
		t.Fatalf("الغلاف الأصلي جزء من البند: %v", err)
	}
	src := string(b)
	if !strings.Contains(src, "sendDone = Signal(object)") {
		t.Fatal("مفيش إشارة بترجّع الرد لخيط الواجهة")
	}
	if !strings.Contains(src, "self.sendDone.connect(self._on_send_done)") {
		t.Fatal("الإشارة مش متوصّلة بحاجة")
	}
	start := strings.Index(src, "def send_msg(self, text):")
	end := strings.Index(src, "def _on_send_done(self, r):")
	if start < 0 || end < start {
		t.Fatal("send_msg أو _on_send_done مش موجودين")
	}
	body := src[start:end]
	work := strings.Index(body, "def work():")
	call := strings.Index(body, `api("/api/chat/send"`)
	if work < 0 || call < 0 {
		t.Fatalf("الطلب لازم يبقى جوه خيط: work=%d call=%d", work, call)
	}
	if call < work {
		t.Fatal("الطلب لسه على خيط الواجهة: النافذة هتتجمد زي الأول")
	}
	if !strings.Contains(body, "threading.Thread(target=work") {
		t.Fatal("مفيش خيط بيشغّل الطلب")
	}
	// الحالة لازم تظهر قبل ما الطلب يبدأ، مش بعده
	if strings.Index(body, "show_pending(text)") > strings.Index(body, "threading.Thread") {
		t.Fatal("سطر «بيفكر» لازم يظهر قبل ما الطلب يبدأ")
	}
	if !strings.Contains(src, "def show_pending(self, text):") || !strings.Contains(src, "def clear_pending(self):") {
		t.Fatal("سطر الانتظار لازم يظهر ويتشال")
	}
}

// A chat send must stay cheap on our side: one provider call, no full project read, no
// retry loop. The threshold is generous on purpose (the number is milliseconds today), so
// it catches a structural regression, not machine noise.
func TestAChatSendStaysCheapWithARealHistory(t *testing.T) {
	var calls int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"data":[{"id":"deepseek-v3"}]}`))
			return
		}
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"model": "deepseek-v3", "choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": "تمام"}}}})
	}))
	defer up.Close()

	g := testGW(t)
	setup(g, []Provider{{ID: "p1", BaseURL: up.URL, Enabled: true, LimitScope: "model"}},
		[]Account{{ID: "a1", Provider: "p1", Label: "A", Key: "K", Enabled: true}},
		map[string][]string{"p1": {"deepseek-v3"}})
	srv := httptest.NewServer(g.Handler())
	defer srv.Close()

	dir := filepath.Join(g.P.Root, "projects", "heavy")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 60; i++ {
		os.WriteFile(filepath.Join(dir, "f"+string(rune('a'+i%26))+".go"), []byte(strings.Repeat("func x() {}\n", 200)), 0o644)
	}
	for i := 0; i < 30; i++ {
		g.addChat("heavy", "user", strings.Repeat("سؤال قديم ", 15))
		g.addChat("heavy", "company", strings.Repeat("رد قديم ", 30))
	}
	start := time.Now()
	out, err := http_post(srv.URL+"/api/chat/send", `{"Project":"heavy","Text":"ازاي أبدأ مشروع جديد؟"}`)
	took := time.Since(start)
	if err != nil || strings.Contains(out, `"error"`) {
		t.Fatalf("send failed: %v %s", err, out)
	}
	if n := atomic.LoadInt32(&calls); n != 1 {
		t.Fatalf("الطلب اتبعت للمزود %d مرة، لازم مرة واحدة (مفيش retry صامت)", n)
	}
	if took > 1500*time.Millisecond {
		t.Fatalf("الشات قعد %d مللي قبل ما الموديل يبدأ، ده كتير: في حاجة بتتعاد كل رسالة", took.Milliseconds())
	}
	t.Logf("chat send overhead: %d ms with 30 messages and 60 project files", took.Milliseconds())
}
