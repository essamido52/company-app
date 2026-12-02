package app

import (
	"encoding/json"
	"errors"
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
// billing keywords in the body). Mo's rule: paid models are treated as
// nonexistent — never listed, never probed, never routed to.
func (g *Gateway) blockPaid(p Provider, model, reason string) {
	g.mu.Lock()
	g.paidBlocked[p.ID+"/"+model] = true
	g.mu.Unlock()
	g.updateLog("model excluded as paid: " + p.ID + "/" + model + " (" + reason + ")")
	go g.saveState()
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
			continue
		}
		u, d := g.filterUseful(ids)
		g.mu.Lock()
		g.Models[p.ID] = mergeModels(g.Models[p.ID], u)
		g.DesignModels[p.ID] = mergeModels(g.DesignModels[p.ID], d)
		g.mu.Unlock()
		out[p.ID] = "تمام"
	}
	g.mu.Lock()
	writeJSON(g.P.ModelCache(), g.Models)
	writeJSON(g.designPath(), g.DesignModels)
	g.mu.Unlock()
	g.pruneModels() // capability filter: remove what should never be called
	return out
}

func (g *Gateway) fetchModels(p Provider, a Account) ([]string, error) {
	if isPuterProvider(p) {
		return g.puterModels(a.Key)
	}
	req, _ := http.NewRequest("GET", baseURL(p, a)+"/models", nil)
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
		return nil, errors.New("المفتاح مرفوض")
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
		if keepModel(p, id, m.Pricing) {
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
}

var _ = os.Getenv
var _ = time.Now
