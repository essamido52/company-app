// 144 (تكملة): النافذة الأصلية تسمع الكلام بصوت صاحب البرنامج.
//
// الصفحة في المتصفح بتستخدم SpeechRecognition بتاع المتصفح، فالتعرف بيحصل جوه Chrome.
// الغلاف الأصلي Qt ومفيهوش متصفح، فمفيش حاجة تسمع. الحل هنا محلي بالكامل: الغلاف بيسجل
// WAV ويرفعه على /api/speech/transcribe، والتعرف بيتم بمحرك الكلام اللي ويندوز نفسه فيه
// (System.Speech). من غير مفتاح، من غير إنترنت، ومن غير أي خدمة برّه.
//
// الصدق أهم من الشكل: لو مفيش محرك كلام متسطّب، أو إحنا مش على ويندوز، الرد بيقول السبب
// بالحرف وبيرجّع نص فاضي. مفيش نص مخترع ومفيش ادعاء إن المايك شغال.

package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// speechLimit is the most audio one request may carry (60 seconds of 16 kHz mono 16-bit
// is about 1.9 MB; a minute of speech is already a long dictation).
const speechLimit = 8 << 20

var (
	speechMu    sync.Mutex
	speechCache *speechProbe // one probe per process: installing a language needs a restart
)

type speechProbe struct {
	Available bool     `json:"available"`
	Cultures  []string `json:"cultures"` // installed recognizer languages, e.g. ar-EG
	Reason    string   `json:"reason"`   // why it is not available, in Arabic
}

// psRun runs a PowerShell script and returns its stdout. Windows only.
func psRun(ctx context.Context, script string) (string, error) {
	cmd := hiddenCommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// speechRecognizers asks Windows which speech recognizers are installed. Cached: the answer
// only changes when someone installs a language, and that needs the program restarted anyway.
func speechRecognizers() speechProbe {
	speechMu.Lock()
	defer speechMu.Unlock()
	if speechCache != nil {
		return *speechCache
	}
	if runtime.GOOS != "windows" {
		speechCache = &speechProbe{Reason: "التعرف على الكلام جوه البرنامج بيستخدم محرك ويندوز، وإحنا مش على ويندوز. على المتصفح بيشتغل عادي."}
		return *speechCache
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := psRun(ctx, "Add-Type -AssemblyName System.Speech; [System.Speech.Recognition.SpeechRecognitionEngine]::InstalledRecognizers() | ForEach-Object { $_.Culture.Name }")
	if err != nil && out == "" {
		speechCache = &speechProbe{Reason: "محرك الكلام بتاع ويندوز مش راضي يرد."}
		return *speechCache
	}
	var cultures []string
	for _, ln := range strings.Split(out, "\n") {
		if ln = strings.TrimSpace(ln); ln != "" {
			cultures = append(cultures, ln)
		}
	}
	if len(cultures) == 0 {
		speechCache = &speechProbe{Reason: "ويندوز مفيهوش أي محرك كلام متسطّب. زوّد لغة الكلام من إعدادات ويندوز (Time & language > Language & region > Speech)."}
		return *speechCache
	}
	speechCache = &speechProbe{Available: true, Cultures: cultures}
	return *speechCache
}

// hasArabicRecognizer is the gate: Arabic speech is only recognized with an Arabic model.
// Handing Arabic audio to an English recognizer returns confident garbage, and the owner
// reads that as "the mic is broken".
func hasArabicRecognizer(cultures []string) bool {
	for _, c := range cultures {
		if strings.HasPrefix(strings.ToLower(c), "ar") {
			return true
		}
	}
	return false
}

// speechArabicReady is what "the native window can hear me" actually means: an Arabic
// recognizer is installed. An English-only machine cannot transcribe Arabic, so it must
// not claim it can.
func speechArabicReady() bool {
	pr := speechRecognizers()
	return pr.Available && hasArabicRecognizer(pr.Cultures)
}

// arabicMissingMessage says exactly what is missing, and tells the owner the microphone
// itself is fine when an English recognizer is there.
func arabicMissingMessage(cultures []string) string {
	msg := "ويندوز مفيهوش محرك كلام عربي متسطّب، فمش هحاول أفهم العربي بمحرك إنجليزي ويطلع كلام ملخبط. " +
		"الحل: Settings > Time & language > Language & region، ضيف العربية، وفعّل حزمة الكلام (Speech) معاها، وبعدين افتح البرنامج تاني."
	if hasEnglishRecognizer(cultures) {
		msg += " المايك نفسه سليم: فيه محرك إنجليزي متسطّب والكلام الإنجليزي بيتعرف عادي."
	} else {
		msg += " ومفيش محرك إنجليزي كمان على الجهاز."
	}
	return msg
}

// hasEnglishRecognizer reports whether English dictation works here, which is how the
// owner can tell a broken microphone from a missing language.
func hasEnglishRecognizer(cultures []string) bool {
	for _, c := range cultures {
		if strings.HasPrefix(strings.ToLower(c), "en") {
			return true
		}
	}
	return false
}

// pickSpeechCulture prefers an Arabic recognizer when one is installed, because that is the
// language the owner speaks; otherwise the first installed one.
func pickSpeechCulture(cultures []string) string {
	for _, c := range cultures {
		if strings.HasPrefix(strings.ToLower(c), "ar") {
			return c
		}
	}
	if len(cultures) > 0 {
		return cultures[0]
	}
	return ""
}

// transcribeWAV recognizes the speech in one PCM WAV file with the Windows engine.
func transcribeWAV(ctx context.Context, wav []byte) (string, error) {
	pr := speechRecognizers()
	if !pr.Available {
		return "", errors.New(pr.Reason)
	}
	if !hasArabicRecognizer(pr.Cultures) {
		return "", errors.New(arabicMissingMessage(pr.Cultures))
	}
	dir, err := os.MkdirTemp("", "zx-speech-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	in := filepath.Join(dir, "in.wav")
	if err := os.WriteFile(in, wav, 0o600); err != nil {
		return "", err
	}
	culture := pickSpeechCulture(pr.Cultures)
	script := "Add-Type -AssemblyName System.Speech; " +
		"$c=[System.Globalization.CultureInfo]::GetCultureInfo('" + culture + "'); " +
		"$r=New-Object System.Speech.Recognition.SpeechRecognitionEngine($c); " +
		"$r.LoadGrammar((New-Object System.Speech.Recognition.DictationGrammar)); " +
		"$r.SetInputToWaveFile('" + in + "'); " +
		"$res=$r.Recognize(); " +
		"if($res){[Console]::Out.Write($res.Text)}else{exit 3}"
	out, err := psRun(ctx, script)
	if err != nil {
		if ee := (&exec.ExitError{}); errors.As(err, &ee) && ee.ExitCode() == 3 {
			return "", errors.New("ماسمعتش كلام واضح في التسجيل")
		}
		return "", errors.New("محرك الكلام مقدرش يقرا التسجيل. جرّب تاني.")
	}
	return out, nil
}

// handleSpeechTranscribe takes a WAV body and returns the recognized text, or an honest
// reason. Nothing is stored: the file is deleted as soon as it is read.
func (g *Gateway) handleSpeechTranscribe(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, speechLimit+1))
	if err != nil {
		writeErr(w, 400, "مقدرتش أقرا الصوت")
		return
	}
	if len(body) > speechLimit {
		writeErr(w, 413, "التسجيل أطول من الحد")
		return
	}
	if len(body) < 44 || !strings.HasPrefix(string(body[:4]), "RIFF") {
		writeErr(w, 400, "المطلوب ملف WAV")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	// العربي أولاً: مفتاح Groq لو موجود، ومحرك ويندوز بعده زي الأول.
	if key := g.groqSpeechKey(); key != "" {
		if text, gerr := transcribeGroq(ctx, key, body); gerr == nil && strings.TrimSpace(text) != "" {
			jsonOut(w, map[string]any{"ok": true, "available": true, "text": strings.TrimSpace(text), "engine": "groq"})
			return
		}
	}
	// من غير مفتاح أو من غير شبكة: whisper.cpp على الجهاز لو الموديل متحمّل.
	if text, ok := g.transcribeOffline(ctx, body); ok {
		jsonOut(w, map[string]any{"ok": true, "available": true, "text": text, "engine": "whisper"})
		return
	}
	text, err := transcribeWAV(ctx, body)
	if err != nil {
		jsonOut(w, map[string]any{"ok": true, "available": false, "text": "", "reason": err.Error()})
		return
	}
	jsonOut(w, map[string]any{"ok": true, "available": true, "text": text})
}

// speechNeedLine هو نفس السطر اللي الواجهة الأصلية بتقوله: مش رسالة خطأ تقنية.
const speechNeedLine = "الصوت محتاج مفتاح Groq أو موديل أوفلاين — الاتنين من صفحة الموديلات."

// speechNote بتوصف المسار اللي بيتكلم فعلاً، مش المسار اللي كان زمان.
//
// السلسلة بقت: مفتاح Groq → موديل أوفلاين على الجهاز → محرك ويندوز كآخر حل.
// التسجيل في النافذة الأصلية شغال دايماً، فمفيش جملة هنا بتقول إنها مش بتسجل.
func speechNote(hasKey bool, off map[string]any, pr speechProbe) string {
	ready := off != nil && off["ready"] == true
	downloading := off != nil && off["downloading"] == true
	switch {
	case hasKey && ready:
		return "التفريغ على Groq (whisper-large-v3) بالعربي، والموديل الأوفلاين جاهز كبديل لو النت قطع."
	case hasKey:
		return "التفريغ على Groq (whisper-large-v3) بالعربي."
	case ready:
		return "التفريغ على جهازك بموديل whisper large-v3-turbo: من غير مفتاح ومن غير إنترنت."
	case downloading:
		return speechNeedLine
	case pr.Available && hasArabicRecognizer(pr.Cultures):
		// آخر حل: محرك ويندوز العربي، وبيتقال كسبب بس، مش كأن المايك واقف.
		return speechNeedLine + " لحد ما واحد منهم يجهّز، التفريغ بيتم بمحرك ويندوز العربي (" + pickSpeechCulture(pr.Cultures) + ")."
	case pr.Available:
		return speechNeedLine + " " + arabicMissingMessage(pr.Cultures)
	default:
		return speechNeedLine
	}
}

// speechSupportJSON is the one honest answer about listening, for every surface.
func speechSupportJSON(hasKey bool, off map[string]any) map[string]any {
	pr := speechRecognizers()
	arabic := pr.Available && hasArabicRecognizer(pr.Cultures)
	ready := off != nil && off["ready"] == true
	out := map[string]any{
		"ok":      true,
		"web":     true,
		"native":  arabic || hasKey || ready, // المايك بيسجل، والسؤال بس على التفريغ
		"english": hasEnglishRecognizer(pr.Cultures),
		"note":    speechNote(hasKey, off, pr),
	}
	if arabic {
		out["cultures"] = pr.Cultures
	}
	return out
}
