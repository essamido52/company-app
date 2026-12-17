package app

// المسار الأوفلاين: الموديل بيتنزّل مرة واحدة ببصمة متحققة، والتقدّم بيبان،
// والتفريغ بيشتغل من غير أي مفتاح. ومفيش ادعاء جاهزية من غير الملفين مع بعض.

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeWhisperCLI بيكتب سكربت بسيط مكان الملف التنفيذي، عشان التست يتحقق من
// التوصيل كله (نداء، وسائط، قراءة النص) من غير ما يحتاج whisper.cpp حقيقي.
func fakeWhisperCLI(t *testing.T, dir string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("ENV-SKIP: السكربت الوهمي مش بيشتغل على ويندوز")
	}
	p := filepath.Join(dir, "whisper-cli")
	body := "#!/bin/sh\n# args: -m model -f file -l ar -nt -np\nfor a in \"$@\"; do case \"$a\" in ar) echo 'عايز أضيف ميزة البحث' ;; esac; done\n"
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestWhisperStatusIsHonestWhenNothingIsInstalled(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// z274: غياب المحرك والموديل الاتنين مفروض هنا، مش متروك للجهاز.
	noWhisperEnv(t)
	st := g.whisperModelStatus()
	if st["binary"] != false || st["model"] != false || st["ready"] != false {
		t.Fatalf("حالة غير صادقة: %v", st)
	}
	if note, _ := st["note"].(string); strings.TrimSpace(note) == "" {
		t.Fatalf("مفيش سبب مكتوب: %v", st)
	}
}

func TestWhisperModelDownloadVerifiesAndBecomesReady(t *testing.T) {
	payload := []byte(strings.Repeat("zaynox-model-", 4096))
	sum := sha256.Sum256(payload)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		w.Write(payload)
	}))
	defer srv.Close()
	oldURL, oldSHA, oldSize := whisperModelURL, whisperModelSHA, whisperModelSize
	whisperModelURL, whisperModelSHA, whisperModelSize = srv.URL, hex.EncodeToString(sum[:]), int64(len(payload))
	defer func() { whisperModelURL, whisperModelSHA, whisperModelSize = oldURL, oldSHA, oldSize }()

	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMPANYAPP_WHISPER", fakeWhisperCLI(t, t.TempDir()))
	bundleModelOnly(t) // z274: الموديل اللي بيتنزّل هو بتاع الباندل، مش موديل البيئة

	if st := g.whisperModelStatus(); st["ready"] != false {
		t.Fatalf("قال جاهز قبل التنزيل: %v", st)
	}
	if res := g.startWhisperDownload(); res["ok"] != true {
		t.Fatalf("التنزيل ما بدأش: %v", res)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		st := g.whisperModelStatus()
		if st["downloading"] == false {
			if st["model"] != true || st["ready"] != true {
				t.Fatalf("التنزيل خلص من غير جاهزية: %v", st)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("التنزيل ما خلصش: %v", st)
		}
		time.Sleep(20 * time.Millisecond)
	}
	got, err := os.ReadFile(g.whisperModelPath())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatalf("الملف المحفوظ مش هو اللي نزل (%d بايت بدل %d)", len(got), len(payload))
	}
}

func TestWhisperDownloadThrowsAwayAMismatchedFile(t *testing.T) {
	payload := []byte("not-the-real-model")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(payload)
	}))
	defer srv.Close()
	oldURL, oldSHA, oldSize := whisperModelURL, whisperModelSHA, whisperModelSize
	whisperModelURL, whisperModelSHA, whisperModelSize = srv.URL, strings.Repeat("ab", 32), int64(len(payload))
	defer func() { whisperModelURL, whisperModelSHA, whisperModelSize = oldURL, oldSHA, oldSize }()

	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMPANYAPP_WHISPER", fakeWhisperCLI(t, t.TempDir()))
	bundleModelOnly(t) // z274: موديل البيئة مايتدخلش في موديل الباندل اللي بنجهّزه
	g.startWhisperDownload()
	deadline := time.Now().Add(10 * time.Second)
	for {
		st := g.whisperModelStatus()
		if st["downloading"] == false {
			if st["model"] != false || st["ready"] != false {
				t.Fatalf("قبل ملف ببصمة غلط: %v", st)
			}
			if errMsg, _ := st["error"].(string); !strings.Contains(errMsg, "بصمة") {
				t.Fatalf("السبب مش واضح: %v", st)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("ما خلصش: %v", st)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := os.Stat(g.whisperModelPath() + ".part"); !os.IsNotExist(err) {
		t.Fatalf("ملف ناقص اتساب على القرص")
	}
}

// من غير مفتاح Groq ومن غير شبكة: التفريغ بيتم على الجهاز وبيرجّع النص.
func TestTranscribeFallsBackToOfflineWhisper(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ENV-SKIP: السكربت الوهمي مش بيشتغل على ويندوز")
	}
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("COMPANYAPP_WHISPER", fakeWhisperCLI(t, dir))
	bundleModelOnly(t) // z274: الموديل اللي التست حاطّه بنفسه، مش موديل البيئة
	// موديل وهمي بالحجم والبصمة اللي الحالة بتتأكد منهم.
	model := g.whisperModelPath()
	os.MkdirAll(filepath.Dir(model), 0o755)
	body := []byte("fake-model")
	oldSHA, oldSize := whisperModelSHA, whisperModelSize
	whisperModelSHA, whisperModelSize = strings.Repeat("cd", 32), int64(len(body))
	defer func() { whisperModelSHA, whisperModelSize = oldSHA, oldSize }()
	if err := os.WriteFile(model, body, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(model+".sha256", []byte(whisperModelSHA+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g.Accounts = nil // مفيش مفتاح Groq خالص

	req := localReq("POST", "http://127.0.0.1/api/speech/transcribe", strings.NewReader(string(wavStub())))
	req.Header.Set("X-Owner-Token", g.ownerToken)
	req.Header.Set("Content-Type", "audio/wav")
	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, req)
	out := rec.Body.String()
	if !strings.Contains(out, `"engine":"whisper"`) || !strings.Contains(out, "البحث") {
		t.Fatalf("المسار الأوفلاين ما اشتغلش: %s", out)
	}
}

// الملاحظة لازم توصف السلسلة الفعلية، ومفيش فيها جملة بتقول إن النافذة مش بتسجل
// ولا إحالة لواجهة الويب: التسجيل الأصلي اتبنى خلاص.
func TestSpeechNoteDescribesTheRealChain(t *testing.T) {
	pr := speechProbe{Available: true, Cultures: []string{"en-US", "ar-EG"}}
	readyOff := map[string]any{"ready": true, "downloading": false}
	dlOff := map[string]any{"ready": false, "downloading": true}

	if note := speechNote(true, readyOff, pr); !strings.Contains(note, "Groq") || !strings.Contains(note, "الأوفلاين") {
		t.Fatalf("مفتاح + موديل جاهز: لازم يقول الاتنين: %s", note)
	}
	if note := speechNote(true, nil, pr); !strings.Contains(note, "Groq") || strings.Contains(note, "ويندوز") {
		t.Fatalf("مفتاح بس: Groq من غير ذكر ويندوز: %s", note)
	}
	if note := speechNote(false, readyOff, pr); !strings.Contains(note, "من غير إنترنت") || strings.Contains(note, "ويندوز") {
		t.Fatalf("موديل جاهز من غير مفتاح: لازم يقول على الجهاز: %s", note)
	}
	if note := speechNote(false, dlOff, pr); note != speechNeedLine {
		t.Fatalf("بينزل: نفس سطر الواجهة بالحرف: %q", note)
	}
	if note := speechNote(false, nil, pr); !strings.Contains(note, speechNeedLine) || !strings.Contains(note, "محرك ويندوز العربي") {
		t.Fatalf("مفيش الاتنين: السطر + ويندوز كآخر حل: %s", note)
	}
	for _, note := range []string{
		speechNote(true, readyOff, pr), speechNote(true, nil, pr), speechNote(false, readyOff, pr),
		speechNote(false, dlOff, pr), speechNote(false, nil, pr),
	} {
		if strings.Contains(note, "Chrome") || strings.Contains(note, "مش بتسجل") || strings.Contains(note, "واجهة الويب") {
			t.Fatalf("جملة قديمة عن التسجيل/واجهة الويب: %s", note)
		}
	}
}
