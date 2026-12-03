package app

// C10: a quick question answered by a light model, with no project attached.
// Nothing is stored in a project and no files are read.

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

const scQuickSystem = `انت مساعد سريع. رد مختصر ومباشر بالعربي المصري وكلمات تقنية إنجليزي.
ماتطولش: ٣ أو ٤ سطور كفاية، ولو السؤال محتاج كود اكتبه قصير. ممنوع الإيموجي.`

// scQuickLLMFn is swappable so the test can answer without a real model.
var scQuickLLMFn func(ctx context.Context, g *Gateway, model, project string, msgs []Msg) (string, string, error)

func scQuickCall(ctx context.Context, g *Gateway, model, question string) (string, string, error) {
	msgs := []Msg{{Role: "system", Content: scQuickSystem}, {Role: "user", Content: question}}
	if scQuickLLMFn != nil {
		return scQuickLLMFn(ctx, g, model, "", msgs)
	}
	return g.chatLLM(ctx, model, "", msgs)
}

func (g *Gateway) handleQuickAsk(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		jsonOut(w, map[string]any{"ok": true, "hint": "ابعت سؤال في POST والرد بييجي من موديل خفيف من غير مشروع."})
		return
	}
	var in struct {
		Question string `json:"question"`
		Model    string `json:"model"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	q := strings.TrimSpace(in.Question)
	if q == "" {
		writeErr(w, 400, "السؤال فاضي، اكتب حاجة أسألها")
		return
	}
	if len([]rune(q)) > 4000 {
		writeErr(w, 400, "السؤال طويل أوي للرد السريع، اختصره")
		return
	}
	model := strings.TrimSpace(in.Model)
	if model == "" {
		model = "auto-light"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	start := time.Now()
	text, used, err := scQuickCall(ctx, g, model, q)
	if err != nil {
		if errors.Is(err, errNoModels) {
			jsonOut(w, scNeutral("مفيش موديل متاح دلوقتي (limits خلصت أو مفيش حسابات). السؤال مش اتبعت.", "no model available"))
			return
		}
		jsonOut(w, map[string]any{"ok": false, "hint": "مقدرتش أجيب رد: " + redact(err.Error())})
		return
	}
	jsonOut(w, map[string]any{"ok": true, "answer": strings.TrimSpace(text), "model": used, "ms": time.Since(start).Milliseconds()})
}
