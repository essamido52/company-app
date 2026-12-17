package app

// 144: reading an answer out loud. When the machine has a voice command, the app renders
// the text to a real WAV file and serves those bytes, so the sound is a file the program
// produced and this test can read it. When the machine has no voice the route says so and
// the page keeps using the browser's own voice instead of pretending it spoke.

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestTTSRendersTheTextToARealWAVFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ENV-SKIP: the stand-in voice below is a shell script; Windows has its own SAPI path")
	}
	dir := t.TempDir()
	// a stand-in for the machine's voice: it writes a real WAV file, so the route's own
	// path (temp file, exec, read the bytes, check the header) runs for real
	script := "#!/bin/sh\nout=\"\"\nwhile [ $# -gt 0 ]; do case \"$1\" in -w) out=\"$2\"; shift 2;; *) shift;; esac; done\nprintf 'RIFF' > \"$out\"\nprintf '\\044\\000\\000\\000WAVEfmt ' >> \"$out\"\nhead -c 400 /dev/zero >> \"$out\"\n"
	if err := os.WriteFile(filepath.Join(dir, "espeak-ng"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	g := testGW(t)

	w := call(g, "/api/tts", map[string]any{"text": "اقرا الرد ده بصوت عالي"})
	if w.Code != 200 {
		t.Fatalf("tts failed: %d %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "audio/") {
		t.Fatalf("the answer must be audio, got %q: %s", ct, w.Body.String())
	}
	b := w.Body.Bytes()
	if len(b) < 44 || string(b[:4]) != "RIFF" {
		t.Fatalf("the route must serve a real WAV file, got %d bytes starting %q", len(b), string(b[:4]))
	}
}

func TestTTSIsHonestWhenTheMachineHasNoVoice(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ENV-SKIP: Windows looks for powershell, which is always there")
	}
	t.Setenv("PATH", t.TempDir()) // a machine with no voice command on it
	g := testGW(t)
	w := call(g, "/api/tts", map[string]any{"text": "اقرا الرد"})
	if w.Code != 200 {
		t.Fatalf("a machine with no voice is not an error: %d %s", w.Code, w.Body.String())
	}
	var out struct {
		Available bool   `json:"available"`
		Note      string `json:"note"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("bad response: %v", err)
	}
	if out.Available {
		t.Fatalf("there is no voice on this machine, the answer must say so: %s", w.Body.String())
	}
	if !strings.Contains(out.Note, "المتصفح") {
		t.Errorf("the note must say the page falls back to the browser voice: %s", out.Note)
	}
}

func TestTTSRefusesAnEmptyText(t *testing.T) {
	g := testGW(t)
	if w := call(g, "/api/tts", map[string]any{"text": "   "}); w.Code != 400 {
		t.Fatalf("an empty text is a bad request, got %d", w.Code)
	}
}

var _ = httptest.NewRecorder

// 144: talking to the app by voice. The composer's mic button has to be wired to the
// listening function, and that function has to put what it heard into the composer.
// A button that only looks like a microphone is worse than none: the person presses it
// and nothing happens, and they cannot tell whether the app or their machine is at fault.
func TestTheMicButtonListensAndFillsTheComposer(t *testing.T) {
	page := uiIndex(t)
	at := strings.Index(page, `id="mic"`)
	if at < 0 {
		t.Fatalf("there is no mic button")
	}
	open := strings.LastIndex(page[:at], "<button")
	close := strings.Index(page[at:], ">")
	if open < 0 || close < 0 {
		t.Fatalf("cannot read the mic button's tag")
	}
	if tag := page[open : at+close]; !strings.Contains(tag, `onclick="mic()"`) {
		t.Fatalf("the mic button must call mic(); a dead button tells the person nothing: %s", tag)
	}
	script := uiScript(t, page)
	start := strings.Index(script, "function mic(){")
	if start < 0 {
		t.Fatalf("there is no mic() to call")
	}
	end := strings.Index(script[start:], "\n")
	if end < 0 {
		end = len(script) - start
	}
	body := script[start : start+end]
	for _, want := range []string{"SpeechRecognition", "ar-EG", "$('ct').value+="} {
		if !strings.Contains(body, want) {
			t.Errorf("mic() must use %s: %s", want, body)
		}
	}
	if !strings.Contains(script, "SpeechRecognition") || !strings.Contains(script, "webkitSpeechRecognition") {
		t.Errorf("the page must accept both names browsers use for speech input")
	}
}
