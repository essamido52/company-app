package app

// z270: العربي الحقيقي — ملف صوت عربي حقيقي بيدخل من نفس مسار المايك.
//
// المايك في النافذة الأصلية بيسجل WAV وبيرفعه على /api/speech/transcribe، فمفيش
// حاجة اسمها «دالة للتست»: التست بيرفع نفس الملف على نفس المسار اللي المايك
// بيرفع عليه. الملفات في testdata تلاوة حقيقية بصوت إنسان ونصها معروف بالحرف.
//
// لو الجهاز مفيهوش محرك تفريغ (مفتاح Groq، أو موديل whisper أوفلاين، أو محرك
// كلام ويندوز عربي) التست بيتخطى بسباب واضح — لأن غياب المحرك مش عطل في البرنامج.
// ولما المحرك موجود، الشرط إن النص الراجع عربي فعلًا وفيه كلمات من اللي اتقالت.

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
)

// arNormalize بيوحّد شكل الحروف عشان المقارنة ماتقعش على همزة أو تشكيل.
func arNormalize(s string) string {
	repl := strings.NewReplacer(
		"أ", "ا", "إ", "ا", "آ", "ا", "ٱ", "ا",
		"ى", "ي", "ة", "ه", "ؤ", "و", "ئ", "ي",
		"ـ", "",
	)
	var b strings.Builder
	for _, r := range repl.Replace(s) {
		if unicode.Is(unicode.Mn, r) { // تشكيل
			continue
		}
		if unicode.IsPunct(r) || unicode.IsSymbol(r) {
			b.WriteRune(' ')
			continue
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// arWords بيرجّع كلمات النص المتوقع بعد التوحيد.
func arWords(s string) []string {
	out := []string{}
	for _, w := range strings.Fields(arNormalize(s)) {
		if len([]rune(w)) > 1 {
			out = append(out, w)
		}
	}
	return out
}

func hasArabicLetters(s string) bool {
	for _, r := range s {
		if r >= 0x0621 && r <= 0x064A {
			return true
		}
	}
	return false
}

func loadArabicFixture(t *testing.T, name string) ([]byte, []string) {
	t.Helper()
	wav, err := os.ReadFile(filepath.Join("testdata", name+".wav"))
	if err != nil {
		t.Fatalf("مفيش ملف الصوت %s: %v", name, err)
	}
	if len(wav) < 1000 || !strings.HasPrefix(string(wav[:4]), "RIFF") {
		t.Fatalf("%s مش WAV سليم (%d بايت)", name, len(wav))
	}
	txt, err := os.ReadFile(filepath.Join("testdata", name+".txt"))
	if err != nil {
		t.Fatalf("مفيش نص الملف %s: %v", name, err)
	}
	want := arWords(string(txt))
	if len(want) < 2 {
		t.Fatalf("نص %s قصير أوي للمقارنة: %q", name, string(txt))
	}
	return wav, want
}

// transcribeArabicFixture بيرفع الملف على نفس مسار المايك ويرجّع الرد مفكوك.
func transcribeArabicFixture(t *testing.T, wav []byte) map[string]any {
	t.Helper()
	g := testGW(t)
	r := localReq("POST", "http://127.0.0.1/api/speech/transcribe", bytes.NewReader(wav))
	r.Header.Set("X-Owner-Token", g.ownerToken)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("كود الرد %d: %s", w.Code, w.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("رد مش مفهوم: %v (%s)", err, w.Body.String())
	}
	return out
}

func TestArabicSpeechComesBackAsArabicText(t *testing.T) {
	wav, want := loadArabicFixture(t, "ar-001001")
	out := transcribeArabicFixture(t, wav)
	text, _ := out["text"].(string)
	if avail, _ := out["available"].(bool); !avail {
		reason, _ := out["reason"].(string)
		t.Skipf("مفيش محرك تفريغ على الجهاز ده، فمفيش إثبات عربي هنا: %s", reason)
	}
	engine, _ := out["engine"].(string)
	if engine == "" {
		engine = "windows"
	}
	if !hasArabicLetters(text) {
		t.Fatalf("النص الراجع مش عربي (%s): %q", engine, text)
	}
	got := arNormalize(text)
	hit := 0
	for _, w := range want {
		if strings.Contains(got, w) {
			hit++
		}
	}
	if hit < 2 {
		t.Fatalf("النص الراجع مافيهوش كلمات من اللي اتقالت (%d من %d: %v) — المحرك %s رجّع: %q",
			hit, len(want), want, engine, text)
	}
	t.Logf("المحرك %s رجّع: %q (طابق %d من %d كلمة)", engine, text, hit, len(want))
}

func TestArabicSpeechSecondClipIsArabicToo(t *testing.T) {
	wav, want := loadArabicFixture(t, "ar-112001")
	out := transcribeArabicFixture(t, wav)
	text, _ := out["text"].(string)
	if avail, _ := out["available"].(bool); !avail {
		reason, _ := out["reason"].(string)
		t.Skipf("مفيش محرك تفريغ على الجهاز ده، فمفيش إثبات عربي هنا: %s", reason)
	}
	if !hasArabicLetters(text) {
		t.Fatalf("النص الراجع مش عربي: %q", text)
	}
	got := arNormalize(text)
	for _, w := range want[:2] {
		if !strings.Contains(got, w) {
			t.Fatalf("كلمة %q من اللي اتقالت مش في النص: %q", w, text)
		}
	}
}
