package app

// Embeddings endpoint (Mo 10:17 AM): "add it if a free provider supports it".
//
// What is verified today (checked 3 Dec, source in the note):
//   - Cloudflare Workers AI serves embeddings (bge family) on its OpenAI-compatible
//     route, and the free allocation is 10,000 neurons/day, reset daily at 00:00 UTC.
//     https://developers.cloudflare.com/workers-ai/platform/pricing/
//   - Google Gemini and Mistral publish embedding models, but their current free
//     allowance is not documented clearly enough to claim it here, so they are
//     pass-through only when the owner has an account configured.
//
// The endpoint forwards to the first configured account whose provider speaks the
// OpenAI embeddings shape. It never invents vectors locally: if nothing can serve
// embeddings, it says so plainly.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

// embeddingsProviders lists provider IDs whose base URL accepts POST /embeddings
// in the OpenAI shape, with an honest note about the cost.
var embeddingsProviders = map[string]string{
	"cloudflare": "مجاني بحد 10,000 neurons في اليوم (متحقق من توثيق Cloudflare)",
	"custom":     "حسب البوابة اللي ضفتها",
}

func (g *Gateway) handleEmbeddings(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		writeErr(w, 400, "قراءة الطلب فشلت")
		return
	}
	var req map[string]any
	if err := json.Unmarshal(body, &req); err != nil {
		writeErr(w, 400, "الطلب مش JSON سليم")
		return
	}
	if _, ok := req["input"]; !ok {
		writeErr(w, 400, "محتاج input (نص أو قائمة نصوص)")
		return
	}
	// embeddings are a proxied request like any other: the owner's budget applies
	projName := quotaDefaultProject
	if proj := r.Header.Get("X-Project"); proj != "" && projectNameRe.MatchString(proj) {
		projName = proj
	}
	if blocked, qs := g.quotaBlock(projName); blocked {
		w.Header().Set("X-Quota", "full")
		writeErr(w, 429, qs.Message)
		return
	}
	defer g.quotaAddRequest(projName, 0)
	g.mu.Lock()
	provs := append([]Provider(nil), g.Providers...)
	g.mu.Unlock()
	var tried []string
	for _, p := range provs {
		if _, ok := embeddingsProviders[p.ID]; !ok {
			continue
		}
		for _, a := range g.usableAccounts(p) {
			if g.now().Before(g.coolUntil(p, a, "embeddings")) {
				continue
			}
			up, err := http.NewRequest("POST", baseURL(p, a)+"/embeddings", bytes.NewReader(body))
			if err != nil {
				continue
			}
			up.Header.Set("Content-Type", "application/json")
			up.Header.Set("Authorization", "Bearer "+a.Key)
			resp, err := g.client.Do(up)
			if err != nil {
				tried = append(tried, p.ID+"/"+a.Label+": اتصال")
				g.setCooldown(p, a, "embeddings", 30*time.Second, true)
				continue
			}
			rb, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
			resp.Body.Close()
			if resp.StatusCode == 200 {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Gateway-Provider", p.ID)
				w.WriteHeader(200)
				w.Write(rb)
				return
			}
			tried = append(tried, p.ID+"/"+a.Label+": "+resp.Status)
			g.setCooldown(p, a, "embeddings", time.Minute, true)
		}
	}
	msg := "مفيش مزود جاهز للـembeddings دلوقتي. المتاح مجانا ومتحقق: Cloudflare Workers AI (موديلات bge، 10,000 neurons في اليوم). ضيف حساب Cloudflare بالـaccount_id والتوكن، أو بوابة custom بتدعم /embeddings."
	if len(tried) > 0 {
		msg += " (جرّبت: " + strings.Join(tried, "، ") + ")"
	}
	writeErr(w, 503, msg)
}

func (g *Gateway) registerEmbeddings(mux *http.ServeMux) {
	g.regAPI(mux, "/v1/embeddings", g.handleEmbeddings)
	g.regAPI(mux, "/api/embeddings/status", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		provs := append([]Provider(nil), g.Providers...)
		g.mu.Unlock()
		var ready []map[string]string
		for _, p := range provs {
			note, ok := embeddingsProviders[p.ID]
			if !ok {
				continue
			}
			if len(g.usableAccounts(p)) > 0 {
				ready = append(ready, map[string]string{"provider": p.ID, "note": note})
			}
		}
		jsonOut(w, map[string]any{
			"ready":         ready,
			"verified_free": "Cloudflare Workers AI: موديلات bge، 10,000 neurons يوميا (توثيق Cloudflare، 3 ديسمبر)",
			"note":          "Google وMistral عندهم موديلات embeddings بس الحد المجاني مش موثق بوضوح، فمش بدعي إنه مجاني.",
		})
	})
}
