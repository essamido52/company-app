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

// arOfflineReady: هل محرك التفريغ الأوفلاين جاهز على الجهاز ده؟
// بيستخدم نفس دوال الإنتاج (whisperCLIPath + whisperActiveModelPath)، فالحكم
// هنا هو نفس حكم البرنامج، مش تخمين من التست.
func arOfflineReady(g *Gateway) bool {
	if whisperCLIPath() == "" {
		return false
	}
	_, ok := g.whisperActiveModelPath()
	return ok
}

// arModelLabel: اسم الموديل اللي المسار الأوفلاين شغال بيه فعلًا، وهل هو
// موديل الإنتاج الافتراضي. اللوج لازم يقول الموديل، عشان اللي بيقرا نتيجة
// التست يعرف على أنهي موديل اتحقق، مش يفترض إنه الافتراضي.
func arModelLabel(g *Gateway) (string, bool) {
	p, ok := g.whisperActiveModelPath()
	if !ok {
		return "", false
	}
	base := filepath.Base(p)
	return base, base == whisperModelFile
}

// arRequireProductionModel بيطبع الموديل، وبيرجّعه. لو الموديل مش موديل
// الإنتاج، التست بيتخطى بسبب موسوم: الإثبات العربي معناه إن المسار اللي مو
// هيستخدمه فعلًا شغال، وموديل تاني (زي base) بيقيس دقة الموديل التاني مش
// المسار. التخطي هنا مش تخفيف للشرط: الشرط (كل الكلمات) بيفضل زي ما هو
// على موديل الإنتاج، والـCI بيشغّل الجوب بموديل الإنتاج.
func arRequireProductionModel(t *testing.T, g *Gateway, ready bool) string {
	t.Helper()
	if !ready {
		return ""
	}
	name, isDefault := arModelLabel(g)
	t.Logf("الموديل المستخدم: %s (الافتراضي في الإنتاج: %s)", name, whisperModelFile)
	if !isDefault {
		t.Skipf("ENV-SKIP: الإثبات العربي بيتشغّل على موديل الإنتاج بس. المطلوب: COMPANYAPP_WHISPER_MODEL=<مسار %s> (ومعاه COMPANYAPP_WHISPER=<مسار whisper-cli>). الجهاز ده شغال بـ%s، فالتست مايقدرش يدّعي إن الإنتاج اتحقق.", whisperModelFile, name)
	}
	return name
}

// arRequireAllWords: كل كلمة معروفة في الملف لازم تكون في النص الراجع.
// الشرط واحد للملفين ومفيش استثناء لموديل أصغر: موديل الإنتاج (turbo) طلّع
// «قل هو الله أحد» مطابق بالحرف على نفس المقطع، فالكلمات كلها شرط عادل.
func arRequireAllWords(t *testing.T, text string, want []string, model string) {
	t.Helper()
	got := arNormalize(text)
	missing := []string{}
	for _, w := range want {
		if !strings.Contains(got, w) {
			missing = append(missing, w)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("ناقص %d كلمة من %d (%v) — الموديل %s رجّع: %q",
			len(missing), len(want), missing, model, text)
	}
}

// transcribeArabicFixture بيرفع الملف على نفس مسار المايك ويرجّع الرد مفكوك.
func transcribeArabicFixture(t *testing.T, g *Gateway, wav []byte) map[string]any {
	t.Helper()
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
	g := testGW(t)
	ready := arOfflineReady(g)
	out := transcribeArabicFixture(t, g, wav)
	text, _ := out["text"].(string)
	if avail, _ := out["available"].(bool); !avail {
		reason, _ := out["reason"].(string)
		if ready {
			// المحرك موجود والرد فاضي: ده عطل، مش غياب محرك.
			t.Fatalf("محرك whisper.cpp والموديل موجودين ورد التفريغ فاضي: %s", reason)
		}
		t.Skipf("ENV-SKIP: مفيش موديل أوفلاين متاح للتفريغ، فمفيش إثبات عربي هنا. المطلوب: COMPANYAPP_WHISPER=<مسار whisper-cli> و COMPANYAPP_WHISPER_MODEL=<مسار %s>. السبب من البرنامج: %s", whisperModelFile, reason)
	}
	engine, _ := out["engine"].(string)
	if engine == "" {
		engine = "windows"
	}
	// لما المحرك الأوفلاين موجود، الرد لازم ييجي منه هو: محرك ويندوز مش إثبات
	// للمسار اللي البرنامج بيستخدمه فعلًا على جهاز فيه whisper.
	if ready && engine != "whisper" {
		t.Fatalf("المحرك الأوفلاين جاهز والرد جه من %q — لازم whisper يسبق محرك ويندوز", engine)
	}
	if !hasArabicLetters(text) {
		t.Fatalf("النص الراجع مش عربي (%s): %q", engine, text)
	}
	model := arRequireProductionModel(t, g, ready)
	arRequireAllWords(t, text, want, model)
	t.Logf("المحرك %s رجّع: %q (طابق %d من %d كلمة)", engine, text, len(want), len(want))
}

func TestArabicSpeechSecondClipIsArabicToo(t *testing.T) {
	wav, want := loadArabicFixture(t, "ar-112001")
	g := testGW(t)
	ready := arOfflineReady(g)
	out := transcribeArabicFixture(t, g, wav)
	text, _ := out["text"].(string)
	if avail, _ := out["available"].(bool); !avail {
		reason, _ := out["reason"].(string)
		if ready {
			t.Fatalf("محرك whisper.cpp والموديل موجودين ورد التفريغ فاضي: %s", reason)
		}
		t.Skipf("ENV-SKIP: مفيش موديل أوفلاين متاح للتفريغ، فمفيش إثبات عربي هنا. المطلوب: COMPANYAPP_WHISPER=<مسار whisper-cli> و COMPANYAPP_WHISPER_MODEL=<مسار %s>. السبب من البرنامج: %s", whisperModelFile, reason)
	}
	engine, _ := out["engine"].(string)
	if ready && engine != "whisper" {
		t.Fatalf("المحرك الأوفلاين جاهز والرد جه من %q — لازم whisper يسبق محرك ويندوز", engine)
	}
	if !hasArabicLetters(text) {
		t.Fatalf("النص الراجع مش عربي: %q", text)
	}
	// نفس حكم الملف الأول بالحرف: كل الكلمات المعروفة، مفيش استثناء لموديل.
	// turbo (الافتراضي في الإنتاج) طلّع المقطع ده مطابق على runner ويندوز،
	// فالشرط بيقيس المسار مش دقة موديل صغير.
	model := arRequireProductionModel(t, g, ready)
	arRequireAllWords(t, text, want, model)
	t.Logf("الملف التاني رجّع: %q (طابق %d من %d كلمة)", text, len(want), len(want))
}
