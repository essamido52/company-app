// 144: النافذة الأصلية تسمع الكلام. الاختبارات دي بتحرس الصدق: على غير ويندوز، أو من غير
// محرك كلام متسطّب، الرد بيقول السبب وبيرجّع نص فاضي. ومفيش ادعاء في الواجهة إن المايك
// شغال غير لما المحرك يكون موجود فعلاً.

package app

import (
	"context"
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
	// z274: «مفيش محرك» بتتشال من البيئة بالقوة، مش بتتفرض بحالة الجهاز.
	noWhisperEnv(t)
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

	out := speechSupportJSON(false, nil)
	if out["native"] != true {
		t.Fatalf("المحرك موجود، لازم يقول إن النافذة بتسمع: %v", out)
	}
	note, _ := out["note"].(string)
	if !strings.Contains(note, "محرك ويندوز العربي") {
		t.Fatalf("الملاحظة لازم تذكر محرك ويندوز كآخر حل: %s", note)
	}
	if strings.Contains(note, "Chrome") || strings.Contains(note, "مش بتسجل") {
		t.Fatalf("مفيش جملة تقول إن النافذة مش بتسجل، ومفيش إحالة لواجهة الويب: %s", note)
	}
	if !strings.Contains(note, "ar-EG") {
		t.Fatalf("لازم يقول إنه اختار محرك عربي لما يكون متسطّب: %s", note)
	}
}

func TestTheNativeShellRecordsAndPostsToTheEngine(t *testing.T) {
	src := readRepoText(t, "..", "..", "native", "zaynox_native.py")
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

// المايك بيتبني في باندل ويندوز، ومحرك الصوت لازم يبقى جوه الباندل وجوه الـzip. الملفات
// اللي بتتبني فعلاً هي اللي في الشجرة (scripts والـworkflow)، مش نسخ جانبية على الجنب:
// مرة اتحرر ملف بناء مش موجود في التار، والنتيجة كانت باندل من غير QtMultimedia.
func TestTheNativeBuildShipsQtMultimediaInsideTheBundleAndTheZip(t *testing.T) {
	root := filepath.Join("..", "..")
	ps1 := filepath.Join(root, "src", "scripts", "build-native-windows.ps1")
	// GitHub runs the workflow at the REPO ROOT, not src/.github: that path never existed
	// in the repo, so a copy there was a ghost that could be edited with no effect.
	yml := filepath.Join(root, ".github", "workflows", "build-native-windows.yml")
	// Only files that always ship are required here. The root wrappers are outside the tree
	// the publisher commits, and a test that requires them fails the CI gate on both OSes
	// for a file the repo does not have (that is exactly what broke runs 149-151).
	for _, f := range []string{ps1, yml} {
		// z235: قراءة موحّدة لنهايات السطور — ويندوز بيسحب الملفات CRLF
		if _, err := os.Stat(f); err != nil {
			t.Fatalf("ملف البناء لازم يبقى في الشجرة اللي بتتبعت: %v", err)
		}
		src := mustRead(t, f)
		for _, ln := range strings.Split(src, "\n") {
			if strings.Contains(ln, "QtMultimedia") && strings.Contains(ln, "exclude") {
				t.Fatalf("%s لسه بيستبعد QtMultimedia من الباندل: %s", filepath.Base(f), strings.TrimSpace(ln))
			}
			if strings.Contains(ln, "QtMultimedia") && (strings.Contains(ln, "del /q") || strings.Contains(ln, "libQt6")) {
				t.Fatalf("%s بيمسح ملفات QtMultimedia بعد البناء: %s", filepath.Base(f), strings.TrimSpace(ln))
			}
		}
	}

	b, err := os.ReadFile(ps1)
	if err != nil {
		t.Fatal(err)
	}
	ps := string(b)
	for _, want := range []string{
		"the bundle has no QtMultimedia",
		"the zip has no QtMultimedia",
		"*mediaplugin.dll",
	} {
		if !strings.Contains(ps, want) {
			t.Fatalf("بناء الباندل لازم يتأكد إن QtMultimedia جوه الباندل وجوه الـzip، ناقص %q", want)
		}
	}
	// QtMultimedia comes with PySide6-Addons, not always with Essentials: the build script
	// installs it by name instead of assuming, and says so when it cannot be installed.
	if !strings.Contains(ps, "PySide6-Addons") || !strings.Contains(ps, "import PySide6.QtMultimedia") {
		t.Fatalf("السكربت لازم يتأكد من PySide6.QtMultimedia ويسمّي PySide6-Addons لو ناقص")
	}
	by, err := os.ReadFile(yml)
	if err != nil {
		t.Fatal(err)
	}
	workflow := string(by)
	// المصدر واحد: الـworkflow بينادي السكربت، والفحوص نفسها عايشة جوه السكربت. تست مربوط
	// بمكان الشيك (نص في ملف معيّن) بيكسر البوابة لما الشيك يتحرك، زي ما حصل في z90.
	if !strings.Contains(workflow, "src/scripts/build-native-windows.ps1") {
		t.Fatalf("الـworkflow لازم ينادي src/scripts/build-native-windows.ps1، مش وصفة تانية")
	}
	for _, dup := range []string{"cmake", "git clone", "Compress-Archive", "pyinstaller --"} {
		if strings.Contains(workflow, dup) {
			t.Fatalf("الـworkflow فيه خطوة بناء مكرّرة (%q) بدل ما ينادي السكربت", dup)
		}
	}
	if _, err := os.Stat(filepath.Join("..", "..", "src", ".github")); err == nil {
		t.Fatalf("src/.github مش موجود في الريبو، والنسخة اللي فيه بتتعدّل ومبتأثرش على أي حاجة")
	}
	for _, w := range []string{filepath.Join(root, "build-native.bat"), filepath.Join(root, "build-native.sh")} {
		wb, err := os.ReadFile(w)
		if err != nil {
			continue // مش في الريبو: مفيش حاجة نتأكد منها، ومش سبب نفشّل البوابة
		}
		if !strings.Contains(string(wb), "build-native-windows.ps1") {
			t.Fatalf("%s لازم ينادي نفس الوصفة، مش وصفة تانية", filepath.Base(w))
		}
	}
}

// ويندوز مابيوفرش محرك كلام عربي في System.Speech (اللغات المدعومة إنجليزي وفرنسي وألماني
// وياباني وصيني وإسباني بس). فلما يبقى فيه محرك إنجليزي بس، لازم نرفض العربي ونقول السبب
// بدل ما نطلع نص ملخبط، ونقول إن المايك نفسه سليم.
func TestArabicIsRefusedRatherThanGuessedByAnEnglishRecognizer(t *testing.T) {
	speechMu.Lock()
	kept := speechCache
	speechCache = &speechProbe{Available: true, Cultures: []string{"en-US"}}
	speechMu.Unlock()
	defer func() { speechMu.Lock(); speechCache = kept; speechMu.Unlock() }()

	if speechArabicReady() {
		t.Fatal("محرك إنجليزي بس، مينفعش نقول إن العربي بيتعرف")
	}
	if _, err := transcribeWAV(context.Background(), tinyWAV()); err == nil {
		t.Fatal("لازم يرفض التعرف على العربي بمحرك إنجليزي")
	} else {
		msg := err.Error()
		if !strings.Contains(msg, "محرك كلام عربي") || !strings.Contains(msg, "Language & region") {
			t.Fatalf("الرسالة لازم تقول الناقص والحل: %s", msg)
		}
		if !strings.Contains(msg, "المايك نفسه سليم") {
			t.Fatalf("لازم تقول إن المايك شغال للإنجليزي: %s", msg)
		}
	}
	out := speechSupportJSON(false, nil)
	if out["native"] != false || out["english"] != true {
		t.Fatalf("الرد لازم يقول عربي لأ وإنجليزي أيوه: %v", out)
	}
	note, _ := out["note"].(string)
	if !strings.Contains(note, "محرك كلام عربي") {
		t.Fatalf("الملاحظة لازم تقول السبب: %s", note)
	}
}

func TestArabicRecognizerMakesTheNativeMicHonest(t *testing.T) {
	speechMu.Lock()
	kept := speechCache
	speechCache = &speechProbe{Available: true, Cultures: []string{"en-US", "ar-EG"}}
	speechMu.Unlock()
	defer func() { speechMu.Lock(); speechCache = kept; speechMu.Unlock() }()
	if !speechArabicReady() {
		t.Fatal("فيه ar-EG، لازم يقول جاهز")
	}
	if out := speechSupportJSON(false, nil); out["native"] != true {
		t.Fatalf("لازم يقول إن النافذة بتسمع العربي: %v", out)
	}
}
