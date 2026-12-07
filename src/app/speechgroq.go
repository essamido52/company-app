package app

// الصوت بالعربي: Whisper large-v3 على Groq.
//
// محرك ويندوز اللي في speechstt.go إنجليزي على أغلب الأجهزة، والعربي عليه مش مضمون.
// محمد بيتكلم عربي، فالمايك لازم يشتغل عربي. المسار الأساسي بقى Groq بمفتاح المستخدم
// نفسه اللي البرنامج بيجمعه أصلاً من صفحة الموديلات، وبيتبعت معاه language=ar صريح.
// مفيش مفتاح ومفيش إنترنت؟ بنرجع لمحرك ويندوز زي الأول بدل ما الزرار يبقى ميت.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

// متغيرات مش ثوابت عشان التست يوجّهها على سيرفر مزيّف بدل ما يطلع على الشبكة.
var (
	groqSTTURL   = "https://api.groq.com/openai/v1/audio/transcriptions"
	groqSTTModel = "whisper-large-v3"
	speechHTTP   = &http.Client{Timeout: 90 * time.Second}
)

// groqSpeechKey بيرجّع أول مفتاح Groq مفعّل، أو "" لو مفيش.
func (g *Gateway) groqSpeechKey() string {
	if g == nil {
		return ""
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, a := range g.Accounts {
		if a.Provider == "groq" && a.Enabled && strings.TrimSpace(a.Key) != "" {
			return a.Key
		}
	}
	return ""
}

// transcribeGroq بيبعت الـWAV لـGroq ويرجّع النص المتعرّف عليه.
func transcribeGroq(ctx context.Context, key string, wav []byte) (string, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range map[string]string{"model": groqSTTModel, "language": "ar", "response_format": "json"} {
		if err := mw.WriteField(k, v); err != nil {
			return "", err
		}
	}
	fw, err := mw.CreateFormFile("file", "speech.wav")
	if err != nil {
		return "", err
	}
	if _, err := fw.Write(wav); err != nil {
		return "", err
	}
	if err := mw.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", groqSTTURL, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := speechHTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return "", errors.New("مفتاح Groq مرفوض")
	}
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("Groq رجّع %d", resp.StatusCode)
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	return strings.TrimSpace(out.Text), nil
}
