package app

// 144: the mic button is drawn on every surface, and where the surface cannot listen it says
// so instead of hiding. The native window has no speech recognition yet, so its button asks
// the app for the truth and shows it; the page does the same when the browser has no
// recognition. Nothing about the sound may outlive the page.

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSpeechSupportTellsTheTruthAboutEverySurface(t *testing.T) {
	g := testGW(t)
	r := localReq("GET", "http://127.0.0.1/api/speech/support", nil)
	r.Header.Set("X-Owner-Token", g.ownerToken)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("code %d: %s", w.Code, w.Body.String())
	}
	var out struct {
		OK     bool   `json:"ok"`
		Web    bool   `json:"web"`
		Native bool   `json:"native"`
		Note   string `json:"note"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK || !out.Web {
		t.Fatalf("الواجهة بتسمع، لازم تقول كده: %s", w.Body.String())
	}
	// النافذة الأصلية بقت بتسجل صوت (بند 144)، فالصدق مش "لأ" دايماً: الرد لازم يطابق
	// المحرك اللي على الجهاز. على جهاز فيه محرك كلام native=true والملاحظة تقول إنه شغال
	// هنا، وعلى جهاز مفيهوش false والملاحظة تقول السبب. الاتنين مرفوضين لو ادّعوا غير الحقيقة.
	want := speechArabicReady() // "بتسمعني" معناها محرك عربي، مش أي محرك
	if out.Native != want {
		t.Fatalf("الرد قال native=%v والمحرك على الجهاز ده %v: %s", out.Native, want, w.Body.String())
	}
	if out.Native {
		if !strings.Contains(out.Note, "شغال هنا") {
			t.Errorf("المحرك موجود، فالملاحظة لازم تقول إن الكلام شغال هنا: %s", out.Note)
		}
	} else if !strings.Contains(out.Note, "النافذة الأصلية") {
		t.Errorf("المحرك مش موجود، فالملاحظة لازم تقول السبب: %s", out.Note)
	}
}

func TestTheNativeMicButtonIsAlwaysThereAndSaysWhenItCannotListen(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "native", "zaynox_native.py"))
	if err != nil {
		t.Fatalf("الغلاف الأصلي جزء من البند: %v", err)
	}
	src := string(b)
	chat := src[strings.Index(src, "class ChatPage"):]
	if !strings.Contains(chat, "self.micBtn = QPushButton") {
		t.Fatalf("مفيش زرار مايك في نافذة المحادثة الأصلية")
	}
	if !strings.Contains(chat, "self.micBtn.clicked.connect(self.mic_press)") {
		t.Fatalf("زرار المايك مش متوصّل بحاجة")
	}
	if !strings.Contains(chat, `QPushButton("🎤 مايك")`) {
		t.Fatalf("الزرار لازم يبقى مكتوب عليه «مايك» بالحروف، مش رمز بس (الرمز بيتطلع مربع على أنظمة مفيهاش خط الإيموجي)")
	}
	if strings.Contains(chat, "micBtn.setVisible(False)") || strings.Contains(chat, "micBtn.hide()") {
		t.Fatalf("الزرار ما يختفيش: لازم يظهر دايماً ويقول إن الميزة مش مدعومة")
	}
	if !strings.Contains(chat, "def mic_press") || !strings.Contains(chat, "/api/speech/support") {
		t.Fatalf("الزرار لازم يسأل البرنامج ويقول الحقيقة")
	}
}

func TestThePageStopsItsSoundWhenItGoesAway(t *testing.T) {
	page := uiIndex(t)
	if !strings.Contains(page, "addEventListener('pagehide'") {
		t.Fatalf("مفيش وقف للصوت لما الصفحة تقفل")
	}
	block := page[strings.Index(page, "addEventListener('pagehide'"):]
	end := strings.Index(block, "});")
	if end < 0 {
		t.Fatalf("هاندلر pagehide مش مقفول")
	}
	for _, want := range []string{"speechSynthesis.cancel()", "_ttsA", "beep.ctx"} {
		if !strings.Contains(block[:end], want) {
			t.Errorf("وقف الصوت لازم يغطي %s", want)
		}
	}
}
