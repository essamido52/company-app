package app

// 144: reading an answer out loud. The page's own voice is used when the browser has one;
// when the machine has a voice command (espeak-ng or espeak on Linux, SAPI on Windows) the
// app can also render the text to a real WAV file and play that. The difference matters:
// the file is something the program produced and this code can be checked byte by byte,
// instead of trusting that a browser in the background really spoke.

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type ttsVoice struct {
	name string
	args func(text, out string) []string
}

// findTTSVoice returns a command that writes a WAV file, or false when this machine has no
// voice. Nothing is downloaded and nothing is sent anywhere: the voice is the one already
// installed.
func findTTSVoice() (ttsVoice, bool) {
	if runtime.GOOS == "windows" {
		if _, err := lookPathFn("powershell"); err == nil {
			return ttsVoice{name: "sapi", args: func(text, out string) []string {
				script := "Add-Type -AssemblyName System.Speech; $s=New-Object System.Speech.Synthesis.SpeechSynthesizer; $s.SetOutputToWaveFile('" + out + "'); $s.Speak([Console]::In.ReadToEnd()); $s.Dispose()"
				return []string{"-NoProfile", "-NonInteractive", "-Command", script}
			}}, true
		}
		return ttsVoice{}, false
	}
	for _, name := range []string{"espeak-ng", "espeak"} {
		if _, err := lookPathFn(name); err == nil {
			return ttsVoice{name: name, args: func(text, out string) []string {
				return []string{"-w", out, text}
			}}, true
		}
	}
	return ttsVoice{}, false
}

// speakToWAV runs the voice once and returns the bytes it wrote. It is bounded: the text is
// capped by the caller, the process gets a deadline, and a file over 8MB is refused.
func speakToWAV(ctx context.Context, v ttsVoice, text string) ([]byte, error) {
	dir, err := os.MkdirTemp("", "zaynox-tts-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "speech.wav")
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, v.name, v.args(text, out)...)
	if v.name == "sapi" {
		cmd.Stdin = strings.NewReader(text)
	}
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(out)
	if err != nil {
		return nil, err
	}
	if len(b) > 8<<20 {
		return nil, errTTSBig
	}
	return b, nil
}

type ttsErr string

func (e ttsErr) Error() string { return string(e) }

const errTTSBig = ttsErr("الصوت أكبر من الحد")

// handleTTS: POST /api/tts {text} -> audio/wav, or JSON {available:false} when this machine
// has no voice. The page falls back to the browser voice in that case, and says so.
func (g *Gateway) handleTTS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "POST only")
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	text := strings.TrimSpace(in.Text)
	if text == "" {
		writeErr(w, 400, "مفيش نص يتقرا")
		return
	}
	if runes := []rune(text); len(runes) > 1200 {
		text = string(runes[:1200])
	}
	v, ok := findTTSVoice()
	if !ok {
		jsonOut(w, map[string]any{"ok": true, "available": false,
			"note": "مفيش صوت متسطّب على الجهاز ده، فالصفحة بتقرا بصوت المتصفح نفسه"})
		return
	}
	b, err := speakToWAV(r.Context(), v, text)
	if err != nil || len(b) < 44 || !bytes.HasPrefix(b, []byte("RIFF")) {
		jsonOut(w, map[string]any{"ok": true, "available": false, "voice": v.name,
			"note": "صوت الجهاز مردّش بملف سليم، فالصفحة بتقرا بصوت المتصفح"})
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Content-Length", itoa(len(b)))
	w.WriteHeader(200)
	w.Write(b)
}

func (g *Gateway) registerTTS(mux *http.ServeMux) {
	g.regAPI(mux, "/api/tts", g.handleTTS)
	// one honest answer about listening, for every surface: the page can, the native window
	// cannot yet, so a mic button is drawn everywhere and says which is which
	g.regAPI(mux, "/api/speech/support", g.handleSpeechSupport)
	g.regAPI(mux, "/api/speech/transcribe", g.handleSpeechTranscribe)
	// حالة الموديل الأوفلاين وتنزيله: الواجهة بتسأل وتشوف التقدّم، والتنزيل نفسه
	// في الخلفية فما بيمنعش أي حاجة تانية.
	g.regAPI(mux, "/api/speech/model", g.handleSpeechModel)
}

func (g *Gateway) handleSpeechSupport(w http.ResponseWriter, r *http.Request) {
	// المسار الأوفلاين جزء من نفس الإجابة: الواجهة تعرف تقول الحقيقة قبل ما حد
	// يدوس المايك، مش بعد ما يفشل. والملاحظة بتتبني من السلسلة الفعلية.
	off := g.whisperModelStatus()
	out := speechSupportJSON(g.groqSpeechKey() != "", off)
	out["offline"] = off
	out["offlineReady"] = off["ready"]
	hasKey := g.groqSpeechKey() != ""
	out["groqKey"] = hasKey
	// المايك شغال لو فيه مفتاح Groq أو الموديل الأوفلاين جاهز؛ غير كده الواجهة
	// بتقول السطر الواضح بدل ما تسجّل وتسيب النتيجة فاضية.
	if hasKey {
		out["native"] = true
		out["engine"] = "groq"
	}
	if off["ready"] == true {
		out["native"] = true
		out["engine"] = "whisper"
	}
	// micReady هي اللي بتقرر: مفتاح Groq أو موديل أوفلاين جاهز. محرك ويندوز لوحده
	// مش كفاية للعربي، فماينفعش يخلي المايك يبان شغال.
	out["micReady"] = hasKey || off["ready"] == true
	jsonOut(w, out)
}
