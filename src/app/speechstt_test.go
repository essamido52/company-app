// 144: النافذة الأصلية تسمع الكلام. الاختبارات دي بتحرس الصدق: على غير ويندوز، أو من غير
// محرك كلام متسطّب، الرد بيقول السبب وبيرجّع نص فاضي. ومفيش ادعاء في الواجهة إن المايك
// شغال غير لما المحرك يكون موجود فعلاً.

package app

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tinyWAV is a valid 44-byte PCM header with no samples.
func tinyWAV() []byte {
	h := make([]byte, 44)
	copy(h[0:], "RIFF")
	copy(h[8:], "WAVEfmt ")
	copy(h[36:], "data")
	return h
}

func TestSpeechTranscribeIsHonestWhenTheEngineIsNotThere(t *testing.T) {
	g := testGW(t)
	speechMu.Lock()
	kept := speechCache
	speechCache = &speechProbe{Reason: "مفيش محرك كلام على الجهاز"}
	speechMu.Unlock()
	defer func() { speechMu.Lock(); speechCache = kept; speechMu.Unlock() }()

	r := localReq("POST", "http://127.0.0.1/api/speech/transcribe", strings.NewReader(string(tinyWAV())))
	r.Header.Set("X-Owner-Token", g.ownerToken)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("code %d: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, `"available":false`) {
		t.Fatalf("لازم يقول إن المحرك مش موجود: %s", body)
	}
	if !strings.Contains(body, "مفيش محرك كلام") {
		t.Fatalf("لازم يقول السبب بالحرف: %s", body)
	}
	if !strings.Contains(body, `"text":""`) {
		t.Fatalf("مفيش نص مخترع لما مفيش محرك: %s", body)
	}
}

func TestSpeechTranscribeRejectsWhatIsNotAWAV(t *testing.T) {
	g := testGW(t)
	r := localReq("POST", "http://127.0.0.1/api/speech/transcribe", strings.NewReader("hello"))
	r.Header.Set("X-Owner-Token", g.ownerToken)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatalf("code %d, لازم 400: %s", w.Code, w.Body.String())
	}
}

func TestSpeechSupportSaysItWorksOnlyWhenTheEngineIsReallyThere(t *testing.T) {
	speechMu.Lock()
	kept := speechCache
	speechCache = &speechProbe{Available: true, Cultures: []string{"en-US", "ar-EG"}}
	speechMu.Unlock()
	defer func() { speechMu.Lock(); speechCache = kept; speechMu.Unlock() }()

	out := speechSupportJSON()
	if out["native"] != true {
		t.Fatalf("المحرك موجود، لازم يقول إن النافذة بتسمع: %v", out)
	}
	note, _ := out["note"].(string)
	if !strings.Contains(note, "شغال هنا كمان") {
		t.Fatalf("الملاحظة لازم تقول إنه شغال هنا: %s", note)
	}
	if !strings.Contains(note, "ar-EG") {
		t.Fatalf("لازم يقول إنه اختار محرك عربي لما يكون متسطّب: %s", note)
	}
}

func TestTheNativeShellRecordsAndPostsToTheEngine(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "native", "zaynox_native.py"))
	if err != nil {
		t.Fatalf("الغلاف الأصلي جزء من البند: %v", err)
	}
	src := string(b)
	for _, want := range []string{
		"from PySide6.QtMultimedia import",
		"QAudioSource",
		"QAudioFormat",
		"def _rec_start",
		"/api/speech/transcribe",
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("الغلاف لازم يسجل ويرفع للـengine: ناقص %q", want)
		}
	}
}
