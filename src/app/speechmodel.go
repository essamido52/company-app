package app

// الصوت بالعربي من غير إنترنت: whisper.cpp مع موديل large-v3-turbo.
//
// المسار الأساسي هو Groq (speechgroq.go)، وده المسار اللي بيشتغل من غير مفتاح
// ومن غير شبكة. الملف التنفيذي whisper-cli.exe بيتشحن جوه الباندل من الـCI (مش
// بيتنزّل على جهاز المستخدم)، واللي بيتنزّل هنا هو ملف الموديل بس: بيانات، مرة
// واحدة، بتقدّم ظاهر، ومن غير ما يوقف الواجهة.
//
// الصدق زي العادة: الحالة بتقول بالحرف إيه الموجود وإيه الناقص، ومفيش نسبة مزيفة.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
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

// الموديل اللي اتقرر: ggml-large-v3-turbo-q5_0 (q5_1 مش منشور للتربو).
// البصمة من قايمة المستودع الرسمي على huggingface.co/ggerganov/whisper.cpp.
const whisperModelFile = "ggml-large-v3-turbo-q5_0.bin"

// متغيرات مش ثوابت عشان التست يوجّهها على سيرفر مزيّف بدل الشبكة الحقيقية.
var (
	// البصمة والحجم من قايمة المستودع الرسمي، والإصدار مثبّت في الكود.
	whisperModelSHA  = "394221709cd5ad1f40c46e6031ca61bce88931e6e088c188294c6d5a55ffa7e2"
	whisperModelSize = int64(574041195)
	whisperModelURL  = "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/" + whisperModelFile
	whisperDLHTTP    = &http.Client{} // من غير timeout كلي: التنزيل نص جيجا
	whisperBinName   = "whisper-cli.exe"
	whisperRun       = runWhisperCLI
)

// whisperState حالة التنزيل في الذاكرة. واحد بس في المرة، والبرنامج مش بيعمل
// تنزيلين متوازيين لنفس الملف.
type whisperState struct {
	mu          sync.Mutex
	downloading bool
	got         int64
	total       int64
	err         string
	done        bool
}

var whisperJob whisperState

// whisperDir مجلد الموديل جوه مجلد بيانات البرنامج (مش جوه مجلد التسطيب،
// عشان التحديث ما يمسحوش والصلاحيات تبقى متاحة).
func (g *Gateway) whisperDir() string { return filepath.Join(g.P.Data(), "whisper") }

func (g *Gateway) whisperModelPath() string { return filepath.Join(g.whisperDir(), whisperModelFile) }

// whisperCLIPath بيدوّر على الملف التنفيذي في أماكن الباندل المعروفة.
// env COMPANYAPP_WHISPER بيسبق الكل (للتست وللتشغيل من السورس).
func whisperCLIPath() string {
	if v := strings.TrimSpace(os.Getenv("COMPANYAPP_WHISPER")); v != "" {
		if st, err := os.Stat(v); err == nil && !st.IsDir() {
			return v
		}
		return ""
	}
	var roots []string
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		roots = append(roots, dir, filepath.Join(dir, "_internal"), filepath.Join(dir, ".."))
	}
	if wd, err := os.Getwd(); err == nil {
		roots = append(roots, wd)
	}
	names := []string{whisperBinName}
	if runtime.GOOS != "windows" {
		names = append(names, "whisper-cli")
	}
	for _, r := range roots {
		for _, n := range names {
			for _, sub := range []string{"whisper", filepath.Join("_internal", "whisper"), ""} {
				p := filepath.Join(r, sub, n)
				if st, err := os.Stat(p); err == nil && !st.IsDir() {
					return p
				}
			}
		}
	}
	return ""
}

// whisperModelInstalled بيعتبر الموديل موجود لو حجمه مطابق بالظبط. البصمة
// بتتحقق بعد التنزيل، وبنحفظ جنبها علامة صغيرة عشان ما نقراش 547 ميجا كل تشغيل.
func (g *Gateway) whisperModelInstalled() bool {
	st, err := os.Stat(g.whisperModelPath())
	if err != nil || st.IsDir() || st.Size() != whisperModelSize {
		return false
	}
	mark := g.whisperModelPath() + ".sha256"
	b, err := os.ReadFile(mark)
	return err == nil && strings.TrimSpace(string(b)) == whisperModelSHA
}

// whisperModelStatus هي الإجابة الواحدة الصادقة عن المسار الأوفلاين.
func (g *Gateway) whisperModelStatus() map[string]any {
	cli := whisperCLIPath()
	installed := g.whisperModelInstalled()
	whisperJob.mu.Lock()
	dl, got, total, jerr := whisperJob.downloading, whisperJob.got, whisperJob.total, whisperJob.err
	whisperJob.mu.Unlock()
	if total <= 0 {
		total = whisperModelSize
	}
	pct := 0
	if total > 0 && got > 0 {
		pct = int(got * 100 / total)
		if pct > 100 {
			pct = 100
		}
	}
	out := map[string]any{
		"ok":          true,
		"binary":      cli != "",
		"model":       installed,
		"ready":       cli != "" && installed,
		"downloading": dl,
		"got":         got,
		"total":       total,
		"percent":     pct,
		"size":        whisperModelSize,
		"file":        whisperModelFile,
	}
	switch {
	case cli == "" && installed:
		out["note"] = "الموديل الأوفلاين متحمّل، بس محرك whisper.cpp مش جوه النسخة دي. نزّل نسخة فيها الصوت الأوفلاين."
	case cli != "" && !installed && dl:
		out["note"] = fmt.Sprintf("بنزّل الموديل الأوفلاين: %d%% (%s من %s)", pct, mbLabel(got), mbLabel(total))
	case cli != "" && !installed:
		out["note"] = "الموديل الأوفلاين مش متحمّل. بيتنزّل مرة واحدة (حوالي " + mbLabel(whisperModelSize) + ") ويشتغل بعدها من غير إنترنت."
	case jerr != "":
		out["note"] = jerr
	default:
		out["note"] = "الصوت الأوفلاين جاهز: whisper.cpp على جهازك، من غير مفتاح ومن غير إنترنت."
	}
	if jerr != "" {
		out["error"] = jerr
	}
	return out
}

func mbLabel(n int64) string {
	if n <= 0 {
		return "0 ميجا"
	}
	mb := float64(n) / (1024 * 1024)
	if mb < 10 {
		return fmt.Sprintf("%.1f ميجا", mb)
	}
	return fmt.Sprintf("%.0f ميجا", mb)
}

// startWhisperDownload بيبدأ التنزيل في الخلفية ويرجع فوراً: الواجهة ما بتستناش.
func (g *Gateway) startWhisperDownload() map[string]any {
	if whisperCLIPath() == "" {
		return map[string]any{"ok": false, "error": "محرك whisper.cpp مش جوه النسخة دي، فتنزيل الموديل لوحده مش هيفيد"}
	}
	if g.whisperModelInstalled() {
		return map[string]any{"ok": true, "already": true, "note": "الموديل الأوفلاين متحمّل أصلاً."}
	}
	whisperJob.mu.Lock()
	if whisperJob.downloading {
		whisperJob.mu.Unlock()
		return map[string]any{"ok": true, "already": true, "note": "التنزيل شغال بالفعل."}
	}
	whisperJob.downloading = true
	whisperJob.got = 0
	whisperJob.total = whisperModelSize
	whisperJob.err = ""
	whisperJob.done = false
	whisperJob.mu.Unlock()
	go g.downloadWhisperModel()
	return map[string]any{"ok": true, "started": true}
}

// downloadWhisperModel بينزّل على ملف .part وبعد التحقق من البصمة بينقل الاسم.
// أي فشل بيسيب ملف ناقص ما بيتستخدمش.
func (g *Gateway) downloadWhisperModel() {
	fail := func(msg string) {
		whisperJob.mu.Lock()
		whisperJob.downloading = false
		whisperJob.err = msg
		whisperJob.mu.Unlock()
	}
	if err := os.MkdirAll(g.whisperDir(), 0o755); err != nil {
		fail("مقدرتش أجهّز مجلد الموديل: " + err.Error())
		return
	}
	final := g.whisperModelPath()
	part := final + ".part"
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Hour)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", whisperModelURL, nil)
	if err != nil {
		fail("عنوان تنزيل الموديل مش سليم")
		return
	}
	resp, err := whisperDLHTTP.Do(req)
	if err != nil {
		fail("التنزيل وقف: مفيش اتصال بالإنترنت. جرّب تاني لما الشبكة ترجع.")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		fail("سيرفر الموديل رد " + fmt.Sprint(resp.StatusCode) + ". جرّب تاني بعد شوية.")
		return
	}
	total := resp.ContentLength
	if total <= 0 {
		total = whisperModelSize
	}
	whisperJob.mu.Lock()
	whisperJob.total = total
	whisperJob.mu.Unlock()
	f, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		fail("مقدرتش أكتب ملف الموديل: " + err.Error())
		return
	}
	h := sha256.New()
	buf := make([]byte, 1<<20)
	var got int64
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				os.Remove(part)
				fail("الكتابة على القرص وقفت: " + werr.Error())
				return
			}
			h.Write(buf[:n])
			got += int64(n)
			whisperJob.mu.Lock()
			whisperJob.got = got
			whisperJob.mu.Unlock()
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			os.Remove(part)
			fail("التنزيل اتقطع في النص. جرّب تاني، والنزيل بيكمّل من الأول.")
			return
		}
	}
	if err := f.Close(); err != nil {
		os.Remove(part)
		fail("مقدرتش أقفل ملف الموديل: " + err.Error())
		return
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(sum, whisperModelSHA) {
		os.Remove(part)
		fail("الملف اللي نزل مش مطابق للبصمة، فاترمى. جرّب تنزّله تاني.")
		return
	}
	if err := os.Rename(part, final); err != nil {
		os.Remove(part)
		fail("مقدرتش أحفظ الموديل في مكانه: " + err.Error())
		return
	}
	if err := os.WriteFile(final+".sha256", []byte(whisperModelSHA+"\n"), 0o644); err != nil {
		// الموديل سليم؛ العلامة الزايدة مش سبب فشل، بس هنعيد التحقق بعدين.
		_ = err
	}
	whisperJob.mu.Lock()
	whisperJob.downloading = false
	whisperJob.done = true
	whisperJob.got = got
	whisperJob.total = got
	whisperJob.mu.Unlock()
}

// runWhisperCLI بيشغّل whisper-cli على ملف WAV وبيرجّع النص.
func runWhisperCLI(ctx context.Context, cli, model string, wav []byte) (string, error) {
	dir, err := os.MkdirTemp("", "zaynox-whisper-")
	if err != nil {
		return "", errors.New("مقدرتش أجهّز مكان مؤقت للتسجيل")
	}
	defer os.RemoveAll(dir)
	in := filepath.Join(dir, "in.wav")
	if err := os.WriteFile(in, wav, 0o600); err != nil {
		return "", errors.New("مقدرتش أكتب التسجيل على القرص")
	}
	args := []string{"-m", model, "-f", in, "-l", "ar", "-nt", "-np"}
	cmd := exec.CommandContext(ctx, cli, args...)
	cmd.Dir = dir // الملفات المؤقتة بتاعت whisper تفضل جوه مجلد مؤقت
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	runErr := cmd.Run()
	text := cleanWhisperText(out.String())
	if runErr != nil {
		if text != "" { // بعض الإصدارات بتكتب تحذير على stderr وترجع كود غير صفر
			return text, nil
		}
		if ctx.Err() != nil {
			return "", errors.New("التفريغ الأوفلاين خد وقت أطول من المسموح. جرّب تسجيل أقصر.")
		}
		low := strings.ToLower(errb.String())
		if strings.Contains(low, "failed to load") || strings.Contains(low, "no such file") {
			return "", errors.New("موديل الأوفلاين مش مقروء. امسحه من مجلد الموديلات ونزّله تاني.")
		}
		return "", errors.New("محرك whisper.cpp مقدرش يقرا التسجيل. جرّب تاني.")
	}
	if text == "" {
		return "", errors.New("ماسمعتش كلام واضح في التسجيل")
	}
	return text, nil
}

// cleanWhisperText بيشيل سطور الحالة اللي whisper بيطبعها (نسب، أزمنة) وبيسيب الكلام.
func cleanWhisperText(raw string) string {
	var parts []string
	for _, ln := range strings.Split(raw, "\n") {
		s := strings.TrimSpace(ln)
		if s == "" {
			continue
		}
		low := strings.ToLower(s)
		if strings.HasPrefix(low, "whisper_") || strings.HasPrefix(low, "system_info") ||
			strings.HasPrefix(low, "main:") || strings.HasPrefix(low, "ggml_") ||
			strings.HasPrefix(low, "load_") || strings.HasPrefix(low, "error:") {
			continue
		}
		if strings.HasPrefix(s, "[") && strings.Contains(s, "-->") { // طبعاً لو -nt مش مدعوم في الإصدار
			if i := strings.Index(s, "]"); i >= 0 && i+1 < len(s) {
				s = strings.TrimSpace(s[i+1:])
			}
		}
		if s != "" {
			parts = append(parts, s)
		}
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

// transcribeOffline بيجرّب المسار الأوفلاين لو الاتنين موجودين.
func (g *Gateway) transcribeOffline(ctx context.Context, wav []byte) (string, bool) {
	cli := whisperCLIPath()
	if cli == "" || !g.whisperModelInstalled() {
		return "", false
	}
	text, err := whisperRun(ctx, cli, g.whisperModelPath(), wav)
	if err != nil {
		return "", false
	}
	return text, strings.TrimSpace(text) != ""
}

// handleSpeechModel: GET بيرجّع الحالة، POST بيبدأ التنزيل (أو يقول إنه شغال أصلاً).
func (g *Gateway) handleSpeechModel(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "GET":
		jsonOut(w, g.whisperModelStatus())
	case "POST":
		jsonOut(w, g.startWhisperDownload())
	default:
		writeErr(w, 405, "GET أو POST")
	}
}
