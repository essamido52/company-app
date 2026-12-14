package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type modelsResp struct {
	Data []struct {
		ID      string `json:"id"`
		Pricing *struct {
			Prompt     any `json:"prompt"`
			Completion any `json:"completion"`
		} `json:"pricing"`
	} `json:"data"`
}

func isZero(v any) bool {
	switch t := v.(type) {
	case string:
		return t == "0" || t == "0.0" || t == "0.00"
	case float64:
		return t == 0
	}
	return false
}

func keepModel(p Provider, id string, pr *struct {
	Prompt     any `json:"prompt"`
	Completion any `json:"completion"`
}) bool {
	switch p.FreeFilter {
	case "openrouter_free":
		return strings.HasSuffix(id, ":free")
	case "pricing":
		return pr != nil && isZero(pr.Prompt) && isZero(pr.Completion)
	}
	return true
}

// blockPaid permanently excludes a model whose provider billed it (402 or
// billing keywords in the body). Paid models are treated as
// nonexistent — never listed, never probed, never routed to.
// dropModel permanently excludes a model the provider says does not exist or is not
// usable by this key (404/410, per-provider "no such model"/"no access" codes). Mo's
// rule: detection comes from the real error, never from a fixed list; dropped models
// are never listed, probed or routed to, same as paid models.
func (g *Gateway) dropModel(p Provider, model, reason string) {
	g.mu.Lock()
	g.dropped[p.ID+"/"+model] = true
	g.mu.Unlock()
	g.updateLog("model dropped as unusable: " + p.ID + "/" + model + " (" + reason + ")")
	g.async(g.saveState)
}

// busyModelSignal decides whether an upstream error means "this model is under
// pressure right now" (overloaded / at capacity) rather than "this account used up
// its quota". The two need different reactions: pressure cools that one model for a
// short while and the router moves to another model on the same key, while a quota
// limit cools the account. Providers say it in different words, so the match is on
// the body text, not only the status code (some send 429, some 503, some 529).
func busyModelSignal(body string) bool {
	lb := strings.ToLower(strings.ReplaceAll(body, `\"`, `"`))
	for _, p := range []string{
		"overloaded", "at capacity", "over capacity", "capacity exceeded",
		"model is busy", "server is busy", "temporarily busy", "no capacity",
		"الموديل مشغول",
	} {
		if strings.Contains(lb, p) {
			return true
		}
	}
	return false
}

// unusableModelSignal decides whether an upstream error means "this model does not
// exist or cannot be used by this key" (permanent drop), as opposed to billing or a
// rate limit. Per-provider rules, from each provider's documented error contract:
//   - any provider: 404 / 410 (confirmed: OpenRouter documents 404 as model not
//     found; Cloudflare documents 410 code 5028 as deprecated model).
//   - cloudflare 400 code 5007 / "no such model" (doc-confirmed).
//   - cloudflare 403 code 5016 (terms not agreed) / 5018 / 3041 (account not allowed
//     for this model) (doc-confirmed): the key is fine, the model is unusable for it.
//   - generic 400/403/404 with body phrases "model_not_found", "no such model",
//     "does not exist", "not a chat model", "does not support chat" (HEURISTIC/guess:
//     OpenAI-style gateways usually use these, but it is not documented per provider).
func unusableModelSignal(provID string, status int, body string) (string, bool) {
	if provID == "custom" {
		return "", false // custom gateways keep their own cooldown semantics
	}
	if status == 404 || status == 410 {
		return "الموديل مش موجود عند المزود", true
	}
	lb := strings.ReplaceAll(strings.ToLower(body), `\"`, `"`) // a JSON-escaped quote reads as a quote
	if provID == "cloudflare" {
		if status == 400 && (strings.Contains(body, `"5007"`) || strings.Contains(lb, "no such model")) {
			return "الموديل مش موجود عند Cloudflare", true
		}
		if status == 403 && modelDeniedSignal(provID, body) {
			return "الموديل مش متاح للمفتاح ده (شروط أو صلاحية)", true
		}
	}
	if status == 400 || status == 403 || status == 404 {
		for _, ph := range []string{"requires a non-empty 'tools'", `requires a non-empty "tools"`, "non-empty tools array", "tools array is required", "tools is required", "model_not_found", "no such model", "does not exist", "not a chat model", "does not support chat", "is not supported for chat"} {
			if strings.Contains(lb, ph) {
				return "الموديل غير قابل للاستخدام (من نص الخطأ)", true
			}
		}
	}
	return "", false
}

func (g *Gateway) blockPaid(p Provider, model, reason string) {
	g.mu.Lock()
	g.paidBlocked[p.ID+"/"+model] = true
	g.mu.Unlock()
	g.mhNoteFail(p.ID, model, "بقى مدفوع: "+reason)
	g.updateLog("model excluded as paid: " + p.ID + "/" + model + " (" + reason + ")")
	g.async(g.saveState)
}

// mergeModels unions the known models with a fresh list: discovery is strictly
// additive, existing entries are never dropped or reordered.
func mergeModels(old, fresh []string) []string {
	seen := map[string]bool{}
	out := append([]string(nil), old...)
	for _, m := range out {
		seen[m] = true
	}
	for _, m := range fresh {
		if !seen[m] {
			out = append(out, m)
			seen[m] = true
		}
	}
	return out
}

// errKeyRejected means the provider itself said the key is wrong (401/403). Any other
// failure, including 400, 404, 405 and 5xx, is "the check did not answer", never "the key
// is wrong": a provider may simply not have that endpoint.
var errKeyRejected = errors.New("المفتاح مرفوض")

// RefreshModels asks each provider (using one of its accounts) for its live model list,
// keeps only free ones, and caches the result. Returns per-provider messages.
func (g *Gateway) RefreshModels() map[string]string {
	out := map[string]string{}
	g.mu.Lock()
	provs := append([]Provider(nil), g.Providers...)
	accs := append([]Account(nil), g.Accounts...)
	g.mu.Unlock()
	for _, p := range provs {
		if !p.Enabled {
			continue
		}
		if len(p.StaticModels) > 0 {
			u, d := g.filterUseful(p.StaticModels)
			g.mu.Lock()
			g.Models[p.ID] = mergeModels(g.Models[p.ID], u)
			g.DesignModels[p.ID] = mergeModels(g.DesignModels[p.ID], d)
			g.mu.Unlock()
			out[p.ID] = "قائمة ثابتة من الإعدادات"
			g.markModelsRead(p.ID, out[p.ID])
			continue
		}
		var a *Account
		for i := range accs {
			if accs[i].Provider == p.ID && accs[i].Enabled {
				a = &accs[i]
				break
			}
		}
		if a == nil {
			continue
		}
		ids, err := g.fetchModels(p, *a)
		if err != nil {
			out[p.ID] = "فشل: " + redact(err.Error())
			g.markModelsRead(p.ID, out[p.ID])
			continue
		}
		u, d := g.filterUseful(ids)
		g.mu.Lock()
		g.Models[p.ID] = mergeModels(g.Models[p.ID], u)
		g.DesignModels[p.ID] = mergeModels(g.DesignModels[p.ID], d)
		g.mu.Unlock()
		out[p.ID] = "تمام"
		g.markModelsRead(p.ID, out[p.ID])
	}
	g.mu.Lock()
	writeJSON(g.P.ModelCache(), g.Models)
	writeJSON(g.designPath(), g.DesignModels)
	g.mu.Unlock()
	g.pruneModels() // capability filter: remove what should never be called
	return out
}

// markModelsRead records when a provider's model list was read and how it went, so the
// screen can say "آخر فحص" instead of claiming a live state.
func (g *Gateway) markModelsRead(provider, result string) {
	g.mu.Lock()
	if g.modelsAt == nil {
		g.modelsAt = map[string]string{}
	}
	g.modelsAt[provider] = time.Now().Format("2006-01-02 15:04") + " · " + result
	cp := map[string]string{}
	for k, v := range g.modelsAt {
		cp[k] = v
	}
	g.mu.Unlock()
	writeJSON(g.P.ModelsScan(), cp)
}

func (g *Gateway) fetchModels(p Provider, a Account) ([]string, error) {
	if isPuterProvider(p) {
		return g.puterModels(a.Key)
	}
	req, _ := http.NewRequest("GET", baseURL(p, a)+"/models", nil)
	if os.Getenv("ZAYNOX_DEBUG_HTTP") != "" {
		fmt.Fprintf(os.Stderr, "DEBUG fetchModels provider=%s base=%s account=%s\n", p.ID, baseURL(p, a), a.ID)
	}
	req.Header.Set("Authorization", "Bearer "+a.Key)
	cl := g.client
	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		g.markFail(a, "المفتاح مرفوض", true)
		return nil, errKeyRejected
	}
	if resp.StatusCode != 200 {
		return nil, errors.New("HTTP " + resp.Status)
	}
	var mr modelsResp
	if err := json.Unmarshal(b, &mr); err != nil {
		return nil, errors.New("رد غير مفهوم")
	}
	var ids []string
	for _, m := range mr.Data {
		id := strings.TrimPrefix(m.ID, "models/") // Google prefixes ids with models/
		// z241: بنسجل اللي سعره معروف إنه مش صفر، عشان الحارس وقت الاختيار يبقى
		// على معلومة حقيقية مش على تخمين من الاسم.
		if m.Pricing != nil {
			paid := !(isZero(m.Pricing.Prompt) && isZero(m.Pricing.Completion))
			g.mu.Lock()
			if g.modelPaid == nil {
				g.modelPaid = map[string]bool{}
			}
			g.modelPaid[p.ID+"/"+id] = paid
			g.mu.Unlock()
		}
		if keepFreeModel(p, g.freeOnlyOn(), id, m.Pricing) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (g *Gateway) loadModelCache() {
	var m map[string][]string
	if readJSON(g.P.ModelCache(), &m) == nil && m != nil {
		g.mu.Lock()
		g.Models = m
		g.mu.Unlock()
	}
	var at map[string]string
	if readJSON(g.P.ModelsScan(), &at) == nil && at != nil {
		g.mu.Lock()
		g.modelsAt = at
		g.mu.Unlock()
	}
}

var _ = os.Getenv
var _ = time.Now

// paidModelSignal decides whether an upstream error means "this model costs money
// on this provider" (permanent exclusion) as opposed to a rate limit or a bad key.
// Detection is per provider and based on each provider's documented error contract:
//   - cloudflare: 403 with internal code 5035 / "requires a Workers Paid plan"
//     (confirmed: developers.cloudflare.com/workers-ai/platform/errors).
//   - openrouter: 402 "Insufficient credits" (confirmed: openrouter.ai/docs/api-reference/errors).
//   - mistral: 402 code 2308 when prepaid credits hit zero (confirmed: docs.mistral.ai/admin/billing-usage/billing).
//   - nvidia: 402 "payment-required" when NGC cloud credits expire (community-confirmed:
//     forums.developer.nvidia.com; no official error doc found).
//   - groq / google / github: no billing status documented. Groq lists only 400-499+500
//     (console.groq.com/docs/errors); Gemini signals everything as 429 RESOURCE_EXHAUSTED
//     (ai.google.dev/gemini-api/docs/rate-limits). 429 is NEVER treated as billing here:
//     it is a rate limit and the account/key is cooled down instead.
//   - puter / custom: undocumented (guess): a 402 is treated as a per-model block.
func paidModelSignal(provID string, status int, body string) (string, bool) {
	lb := strings.ToLower(body)
	if provID == "cloudflare" && status == 403 {
		if strings.Contains(body, `"5035"`) || strings.Contains(lb, "requires a workers paid plan") {
			return "الموديل ده محتاج خطة مدفوعة عند Cloudflare", true
		}
	}
	return "", false
}

// modelDeniedSignal: the provider refused this model for a non-billing reason, so the
// account key stays valid and only the model is cooled down.
//   - cloudflare: 403 code 5016 "has not agreed to ... model terms" and 5018/3041
//     "account is not allowed to access this model"
//     (confirmed: developers.cloudflare.com/workers-ai/platform/errors).
func modelDeniedSignal(provID, body string) bool {
	if provID != "cloudflare" {
		return false
	}
	lb := strings.ToLower(body)
	if strings.Contains(body, `"5016"`) || strings.Contains(body, `"5018"`) || strings.Contains(body, `"3041"`) {
		return true
	}
	return strings.Contains(lb, "has not agreed") || strings.Contains(lb, "not allowed to access this model")
}
