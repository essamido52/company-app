package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// 192: مو طلب البحث عن مزودين وموديلات مجانية جديدة، وفلتر «مجاني بس» لكل المزودين،
// وفحص كل موديل لوحده قبل ما يتضاف. القاعدة هنا: مفيش قايمة ثابتة للمزودين — بنقرا
// كتالوج عام حقيقي (models.dev) وبنطلع منه المزودين والموديلات المجانية، وبعدين
// بنجرب كل موديل بنداء صغير، واللي يرد بس هو اللي بيتضاف.

// freeCatalogURL is the public catalog the discovery reads. It is one constant so a
// different source can be swapped in one place.
const freeCatalogURL = "https://models.dev/api.json"

// catalogModel is one model in the public catalog.
type catalogModel struct {
	ID   string
	Free bool
}

// catalogProvider is one provider from the public catalog with its free models.
type catalogProvider struct {
	ID      string
	Name    string
	BaseURL string
	Free    []catalogModel
}

// parseFreeCatalog reads the models.dev shape:
//
//	{"<provider>": {"name": "...", "api": "https://...", "models": {"<id>": {"cost": {"input": 0, "output": 0}}}}}
//
// A model with zero input and output cost, or a name that says free, counts as free.
func parseFreeCatalog(data []byte) []catalogProvider {
	var raw map[string]struct {
		Name   string `json:"name"`
		API    string `json:"api"`
		Doc    string `json:"doc"`
		Models map[string]struct {
			ID   string `json:"id"`
			Cost *struct {
				Input  any `json:"input"`
				Output any `json:"output"`
			} `json:"cost"`
			Pricing *struct {
				Prompt     any `json:"prompt"`
				Completion any `json:"completion"`
			} `json:"pricing"`
		} `json:"models"`
	}
	if json.Unmarshal(data, &raw) != nil {
		return nil
	}
	var out []catalogProvider
	for id, p := range raw {
		cp := catalogProvider{ID: id, Name: p.Name, BaseURL: p.API}
		if cp.Name == "" {
			cp.Name = id
		}
		if cp.BaseURL == "" {
			cp.BaseURL = p.Doc
		}
		for mid, m := range p.Models {
			free := looksFreeName(mid)
			if m.Cost != nil && isZero(m.Cost.Input) && isZero(m.Cost.Output) {
				free = true
			}
			if m.Pricing != nil && isZero(m.Pricing.Prompt) && isZero(m.Pricing.Completion) {
				free = true
			}
			if free {
				cp.Free = append(cp.Free, catalogModel{ID: mid, Free: true})
			}
		}
		if len(cp.Free) > 0 {
			sort.Slice(cp.Free, func(i, j int) bool { return cp.Free[i].ID < cp.Free[j].ID })
			out = append(out, cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// looksFreeName is the name-based fallback when a provider publishes no pricing.
func looksFreeName(id string) bool {
	l := strings.ToLower(id)
	return strings.HasSuffix(l, ":free") || strings.Contains(l, "-free") || strings.Contains(l, "free-") ||
		strings.Contains(l, "(free)") || strings.HasPrefix(l, "free")
}

// modelFreeForProvider: هل الموديل ده مجاني عند المزود ده؟ نفس قواعد الاكتشاف
// (FreeFilter بتاع المزود، وبعدها اسم الموديل) بس وقت الاختيار نفسه.
// z240: الفلترة كانت بتحصل وقت جلب القايمة بس، فموديل مدفوع كان ممكن يتنفذ لو
// كان في القايمة قبل ما «مجاني بس» يتشغّل.
func modelFreeForProvider(p Provider, id string) bool {
	if p.Keyless {
		return true
	}
	switch p.FreeFilter {
	case "openrouter_free":
		return strings.HasSuffix(strings.ToLower(id), ":free")
	}
	return looksFreeName(id)
}

// keepFreeModel is the free-only rule for EVERY provider, not OpenRouter alone. A
// provider's own FreeFilter still wins; otherwise the global switch decides, and a
// provider with no pricing at all falls back to the model name.
func keepFreeModel(p Provider, freeOnly bool, id string, pr *struct {
	Prompt     any `json:"prompt"`
	Completion any `json:"completion"`
}) bool {
	switch p.FreeFilter {
	case "openrouter_free":
		if !strings.HasSuffix(id, ":free") {
			return false
		}
	case "pricing":
		if !(pr != nil && isZero(pr.Prompt) && isZero(pr.Completion)) {
			return false
		}
	}
	if !freeOnly {
		return true
	}
	if pr != nil {
		return isZero(pr.Prompt) && isZero(pr.Completion)
	}
	// z241: سعر مش معروف ≠ مدفوع. مزودين كتير طبقاتهم المجانية أسماءها عادية
	// (llama-3.1-8b على Groq مثلًا)، ورفضها بالاسم كان بيقفل البرنامج على المستخدم.
	// اللي بنعرفه إنه مدفوع (سعر مش صفر) بيترفض فوق.
	return true
}

// fetchFreeCatalog downloads the public catalog.
func (g *Gateway) fetchFreeCatalog(ctx context.Context, url string) ([]catalogProvider, error) {
	if url == "" {
		url = freeCatalogURL
	}
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errors.New("الكتالوج رجع HTTP " + resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	cp := parseFreeCatalog(b)
	if len(cp) == 0 {
		return nil, errors.New("الكتالوج فاضي أو شكله مش مفهوم")
	}
	return cp, nil
}

// discoveryResult is what one discovery pass reports, in plain numbers.
type discoveryResult struct {
	CatalogProviders int      `json:"catalog_providers"`
	Matched          int      `json:"matched"`
	Candidates       int      `json:"candidates"`
	Working          []string `json:"working"`
	Failed           []string `json:"failed"`
	Note             string   `json:"note,omitempty"`
}

// discoverFreeModels probes every free model of the providers this machine already has
// a key for, and adds only the models that really answer. Nothing is added from a
// provider with no key: a model without a key is not usable.
func (g *Gateway) discoverFreeModels(ctx context.Context, catalogURL string) discoveryResult {
	res := discoveryResult{}
	cat, err := g.fetchFreeCatalog(ctx, catalogURL)
	if err != nil {
		res.Note = "الاكتشاف ماتمش: " + err.Error()
		return res
	}
	res.CatalogProviders = len(cat)
	g.mu.Lock()
	provs := append([]Provider(nil), g.Providers...)
	known := map[string]map[string]bool{}
	for pid, ms := range g.Models {
		known[pid] = map[string]bool{}
		for _, m := range ms {
			known[pid][m] = true
		}
	}
	g.mu.Unlock()
	for _, cp := range cat {
		p, ok := findProvider(provs, cp.ID)
		if !ok || !p.Enabled {
			continue
		}
		accs := g.usableAccounts(p)
		if len(accs) == 0 {
			continue
		}
		res.Matched++
		for _, m := range cp.Free {
			if known[cp.ID][m.ID] {
				continue
			}
			res.Candidates++
			c := candidate{Prov: p, Acc: accs[0], Model: m.ID}
			status, reason := g.probeOne(c)
			if status == 200 {
				res.Working = append(res.Working, cp.ID+"/"+m.ID)
				g.addModel(cp.ID, m.ID)
				continue
			}
			res.Failed = append(res.Failed, cp.ID+"/"+m.ID+" ("+itoa(status)+" "+reason+")")
			g.dropModel(p, m.ID, reason)
		}
	}
	if len(res.Working) == 0 && len(res.Failed) == 0 {
		res.Note = "مفيش موديل مجاني جديد عند المزودين اللي عندك مفاتيحهم"
	}
	g.updateLog("free discovery: catalog=" + itoa(res.CatalogProviders) + " matched=" + itoa(res.Matched) +
		" candidates=" + itoa(res.Candidates) + " working=" + itoa(len(res.Working)) + " failed=" + itoa(len(res.Failed)))
	return res
}

// findProvider matches a catalog id to a configured provider by id or by host name.
func findProvider(provs []Provider, id string) (Provider, bool) {
	for _, p := range provs {
		if strings.EqualFold(p.ID, id) {
			return p, true
		}
	}
	for _, p := range provs {
		if strings.Contains(strings.ToLower(p.BaseURL), strings.ToLower(id)) {
			return p, true
		}
	}
	return Provider{}, false
}

// addModel adds one model to a provider's list without duplicating it.
func (g *Gateway) addModel(provID, model string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, m := range g.Models[provID] {
		if m == model {
			return
		}
	}
	if g.Models == nil {
		g.Models = map[string][]string{}
	}
	g.Models[provID] = append(g.Models[provID], model)
	sort.Strings(g.Models[provID])
}

// discoveryTimeout bounds one discovery pass.
const discoveryTimeout = 10 * time.Minute
