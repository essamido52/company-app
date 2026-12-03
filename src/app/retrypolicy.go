package app

// D26: retry policy viewer. Shows the policy the router and engine actually use
// (values mirror setCooldown in router.go and the Engine defaults), plus each
// provider's configured cooldown.

import "net/http"

type sdRetryProv struct {
	Provider    string `json:"provider"`
	CooldownSec int    `json:"cooldown_sec"`
}

func (g *Gateway) registerRetryPolicy(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/retry-policy", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		var provs []sdRetryProv
		for _, p := range g.Providers {
			provs = append(provs, sdRetryProv{p.ID, p.CooldownSec})
		}
		g.mu.Unlock()
		engMax, engWait := 5, 60
		if g.Eng != nil {
			engMax, engWait = g.Eng.MaxTry, int(g.Eng.Retry.Seconds())
		}
		rules := []string{
			"لما مزود يرد بـ rate limit، الحساب والموديل بيدخلوا cooldown (من هيدر Retry-After لو موجود، وإلا الافتراضي بتاع المزود).",
			"لو نفس الحد اتكرر، الـ cooldown بيتضاعف كل مرة لحد أقصى 6 ساعات.",
			"أول نجاح بيصفّر العداد.",
			"الـ router بيجرب الموديل التالي في الترتيب قبل ما يستنى.",
			"الـ engine بيحاول النقطة لحد " + itoaSD(engMax) + " مرات، وبيستنى " + itoaSD(engWait) + " ثانية لما مفيش موديل متاح.",
		}
		jsonOut(w, map[string]any{"ok": true, "rules": rules, "backoff_max_hours": 6, "engine_max_tries": engMax, "engine_wait_sec": engWait, "providers": provs})
	})
}
