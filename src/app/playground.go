package app

// D1: model playground. Sends one prompt to ONE chosen model, no auto routing.

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

type sdPlayResult struct {
	Requested string `json:"requested"`
	Model     string `json:"model"`
	Text      string `json:"text"`
	Ms        int64  `json:"ms"`
}

// sdPlay refuses auto-routing names so the answer always comes from the chosen model.
func sdPlay(ctx context.Context, llm LLM, model, system, prompt string) (sdPlayResult, error) {
	model = strings.TrimSpace(model)
	switch strings.ToLower(model) {
	case "", "auto", "auto-build", "auto-strong", "auto-light":
		return sdPlayResult{}, errors.New("اختار موديل محدد (الـ playground مش بيعمل auto routing)")
	}
	if strings.TrimSpace(prompt) == "" {
		return sdPlayResult{}, errors.New("اكتب الـ prompt الأول")
	}
	var msgs []Msg
	if strings.TrimSpace(system) != "" {
		msgs = append(msgs, Msg{"system", system})
	}
	msgs = append(msgs, Msg{"user", prompt})
	t0 := time.Now()
	text, used, err := llm(ctx, model, "", msgs)
	if err != nil {
		return sdPlayResult{}, err
	}
	return sdPlayResult{Requested: model, Model: used, Text: text, Ms: time.Since(t0).Milliseconds()}, nil
}

type sdModelOpt struct {
	Value    string `json:"value"` // "provider|model", exactly what the router accepts
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

func (g *Gateway) sdPlayModels() []sdModelOpt {
	g.mu.Lock()
	provs := append([]Provider(nil), g.Providers...)
	g.mu.Unlock()
	var out []sdModelOpt
	for _, p := range provs {
		if !p.Enabled || len(g.usableAccounts(p)) == 0 {
			continue
		}
		g.mu.Lock()
		ms := append([]string(nil), g.Models[p.ID]...)
		g.mu.Unlock()
		for _, m := range ms {
			out = append(out, sdModelOpt{p.ID + "|" + m, p.ID, m})
		}
	}
	return out
}

func (g *Gateway) registerPlayground(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/playground/models", func(w http.ResponseWriter, r *http.Request) {
		ms := g.sdPlayModels()
		if len(ms) == 0 {
			sdHint(w, "لسه مفيش موديلات متاحة. ضيف حساب وحدّث قائمة الموديلات.", map[string]any{"models": []sdModelOpt{}})
			return
		}
		jsonOut(w, map[string]any{"ok": true, "count": len(ms), "models": ms})
	})
	g.regAPI(mux, "/api/d/playground", func(w http.ResponseWriter, r *http.Request) {
		if !sdPost(w, r) {
			return
		}
		var in struct{ Model, System, Prompt string }
		if sdDecode(r, &in) != nil {
			writeErr(w, 400, "الطلب مش JSON سليم")
			return
		}
		res, err := sdPlay(r.Context(), g.chatLLM, in.Model, in.System, in.Prompt)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		jsonOut(w, map[string]any{"ok": true, "result": res})
	})
}
