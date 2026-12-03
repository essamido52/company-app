package app

// C6: when a vision model is configured, a screenshot can be sent for comparison.
// With nothing configured the answer is a neutral hint, never an error.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type scVisionConfig struct {
	Enabled bool   `json:"enabled"`
	Model   string `json:"model"`
}

func scVisionConfigPath(g *Gateway) string { return scDataFile(g, "vision.json") }

func (g *Gateway) scVisionCfg() scVisionConfig {
	c := scVisionConfig{}
	_ = readJSON(scVisionConfigPath(g), &c)
	c.Model = strings.TrimSpace(c.Model)
	return c
}

// scImageMime guesses the image type from the file extension.
func scImageMime(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	default:
		return "image/png"
	}
}

// scVisionBody builds the OpenAI-style request body with the image as a data URL.
func scVisionBody(model, mime string, image []byte, question string) ([]byte, error) {
	if model == "" {
		return nil, errors.New("مفيش موديل vision متظبط")
	}
	if len(image) == 0 {
		return nil, errors.New("الصورة فاضية")
	}
	if question == "" {
		question = "قارن الصورة بالشكل المتوقع وقولي الفرق في نقاط قصيرة."
	}
	dataURL := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(image)
	body := map[string]any{
		"model": model,
		"messages": []map[string]any{{
			"role": "user",
			"content": []map[string]any{
				{"type": "text", "text": question},
				{"type": "image_url", "image_url": map[string]string{"url": dataURL}},
			},
		}},
	}
	return json.Marshal(body)
}

type scVisionResult struct {
	OK      bool   `json:"ok"`
	Model   string `json:"model,omitempty"`
	Answer  string `json:"answer,omitempty"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

// scVisionCompare sends one screenshot through the gateway and returns the answer.
func scVisionCompare(ctx context.Context, g *Gateway, cfg scVisionConfig, imagePath, question string) scVisionResult {
	if !cfg.Enabled || cfg.Model == "" {
		return scVisionResult{OK: false, Hint: "مفيش موديل vision متظبط. لما تضبط موديل بيقرا صور من الإعدادات، الشاشة هتتبعت للمقارنة تلقائي. لحد ساعتها الفحوصات البصرية بتتوقف عند الفحص العادي."}
	}
	info, err := os.Stat(imagePath)
	if err != nil {
		return scVisionResult{OK: false, Message: "مش لاقي صورة الشاشة: " + filepath.Base(imagePath)}
	}
	if info.Size() > 8<<20 {
		return scVisionResult{OK: false, Message: "الصورة أكبر من 8 ميجا، صغّرها الأول."}
	}
	img, err := os.ReadFile(imagePath)
	if err != nil {
		return scVisionResult{OK: false, Message: "مقدرتش أقرا الصورة: " + err.Error()}
	}
	body, err := scVisionBody(cfg.Model, scImageMime(imagePath), img, question)
	if err != nil {
		return scVisionResult{OK: false, Message: err.Error()}
	}
	req := httptest.NewRequest("POST", "http://127.0.0.1/v1/chat/completions", bytes.NewReader(body)).WithContext(ctx)
	rec := httptest.NewRecorder()
	g.Proxy(rec, req)
	if rec.Code != 200 {
		return scVisionResult{OK: false, Message: fmt.Sprintf("الموديل رفض الصورة (كود %d): %s", rec.Code, strings.TrimSpace(rec.Body.String()))}
	}
	var out struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Choices) == 0 {
		return scVisionResult{OK: false, Message: "رد الموديل مش مفهوم"}
	}
	return scVisionResult{OK: true, Model: out.Model, Answer: strings.TrimSpace(out.Choices[0].Message.Content), Message: "اتقارنت الصورة"}
}

func (g *Gateway) handleVisionCompare(w http.ResponseWriter, r *http.Request) {
	cfg := g.scVisionCfg()
	if r.Method == "GET" {
		out := map[string]any{"enabled": cfg.Enabled, "model": cfg.Model}
		if !cfg.Enabled || cfg.Model == "" {
			out["hint"] = "مفيش موديل vision متظبط، فمقارنة الشاشة متوقفة. باقي الفحوصات شغالة عادي."
		}
		jsonOut(w, out)
		return
	}
	var in struct {
		ImagePath string `json:"image_path"`
		Question  string `json:"question"`
		Model     string `json:"model"`
		Enabled   *bool  `json:"enabled"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	if in.Model != "" || in.Enabled != nil { // saving the setting
		if in.Model != "" {
			cfg.Model = strings.TrimSpace(in.Model)
		}
		if in.Enabled != nil {
			cfg.Enabled = *in.Enabled
		}
		if cfg.Enabled && cfg.Model == "" {
			writeErr(w, 400, "شغلت المقارنة من غير ما تحدد موديل vision")
			return
		}
		if err := writeJSON(scVisionConfigPath(g), cfg); err != nil {
			writeErr(w, 400, "مقدرتش أحفظ إعداد موديل vision")
			return
		}
	}
	if strings.TrimSpace(in.ImagePath) == "" {
		jsonOut(w, map[string]any{"enabled": cfg.Enabled, "model": cfg.Model, "hint": "اختار صورة الشاشة الأول."})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	jsonOut(w, scVisionCompare(ctx, g, cfg, in.ImagePath, in.Question))
}
