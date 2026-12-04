package app

// A suggested daily request limit for OpenRouter, read from OpenRouter itself.
//
// The app has no daily limit of its own for any provider, so plan sizing had nothing to
// count against until the owner typed a number. OpenRouter documents GET /api/v1/key: it
// answers with is_free_tier and free_model_daily_requests {used, limit, remaining} for the
// key (openrouter.ai/docs/api-reference/limits). For a free account that limit is the
// provider's own number (50 a day for an account with less than 10 credits bought), so it is
// shown as a suggestion in the limits screen, ready to use and editable, and labelled with
// where it came from. Any account the provider reports a limit for gets it (a free one, or one
// that bought a little credit and still has the lower ceiling). No answer, no suggestion.
// This is a metadata read: it is not a model request and costs none of the day's requests.

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type tierRec struct {
	Provider  string `json:"provider"`
	Account   string `json:"account"`
	Free      bool   `json:"is_free_tier"`
	Limit     int    `json:"limit"`
	Used      int    `json:"used"`
	Remaining int    `json:"remaining"`
	CheckedAt string `json:"checked_at"`
}

var tierMu sync.Mutex

const tierFreshFor = 10 * time.Minute

func (g *Gateway) tierPath() string { return g.P.Data() + "/provider-tiers.json" }

func (g *Gateway) tierLoad() map[string]tierRec {
	m := map[string]tierRec{}
	readJSON(g.tierPath(), &m)
	return m
}

// fetchOpenRouterTier reads the key's own tier. Anything but a clean 200 with the documented
// fields records nothing: no answer is not a free tier.
func (g *Gateway) fetchOpenRouterTier(p Provider, acc Account) (tierRec, error) {
	req, err := http.NewRequest("GET", baseURL(p, acc)+"/key", nil)
	if err != nil {
		return tierRec{}, err
	}
	req.Header.Set("Authorization", "Bearer "+acc.Key)
	resp, err := keyCheckHTTP(req)
	if err != nil {
		return tierRec{}, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<18))
	if resp.StatusCode != 200 {
		return tierRec{}, errors.New("HTTP " + strconv.Itoa(resp.StatusCode))
	}
	var out struct {
		Data struct {
			IsFreeTier *bool `json:"is_free_tier"`
			Free       *struct {
				Used      int `json:"used"`
				Limit     int `json:"limit"`
				Remaining int `json:"remaining"`
			} `json:"free_model_daily_requests"`
		} `json:"data"`
	}
	if json.Unmarshal(b, &out) != nil || out.Data.IsFreeTier == nil || out.Data.Free == nil || out.Data.Free.Limit <= 0 {
		return tierRec{}, errors.New("الرد مفيهوش حقول الحد اليومي")
	}
	return tierRec{Provider: p.ID, Account: acc.ID, Free: *out.Data.IsFreeTier, Limit: out.Data.Free.Limit,
		Used: out.Data.Free.Used, Remaining: out.Data.Free.Remaining, CheckedAt: time.Now().Format("2006-01-02 15:04:05")}, nil
}

// refreshTiers re-reads every enabled OpenRouter account whose record is older than max.
func (g *Gateway) refreshTiers(max time.Duration) {
	p, ok := g.provByID("openrouter")
	if !ok {
		return
	}
	g.mu.Lock()
	accs := append([]Account(nil), g.Accounts...)
	g.mu.Unlock()
	tierMu.Lock()
	defer tierMu.Unlock()
	recs := g.tierLoad()
	changed := false
	for _, a := range accs {
		if a.Provider != "openrouter" || !a.Enabled || a.Key == "" {
			continue
		}
		if old, ok := recs[a.ID]; ok {
			if t, err := time.ParseInLocation("2006-01-02 15:04:05", old.CheckedAt, time.Local); err == nil && time.Since(t) < max {
				continue
			}
		}
		if r, err := g.fetchOpenRouterTier(p, a); err == nil {
			recs[a.ID] = r
			changed = true
		}
	}
	if changed {
		writeJSON(g.tierPath(), recs)
	}
}

type limitSuggestion struct {
	Limit     int    `json:"limit"`
	Source    string `json:"source"`
	CheckedAt string `json:"checked_at"`
	Remaining int    `json:"remaining"`
	Applied   bool   `json:"applied"` // true while the owner has not set a number of their own
}

// suggestedLimits is provider -> suggestion, only for a free account the provider itself
// reported. The owner's own number always wins, and then Applied is false.
func (g *Gateway) suggestedLimits(own map[string]int) map[string]limitSuggestion {
	tierMu.Lock()
	recs := g.tierLoad()
	tierMu.Unlock()
	out := map[string]limitSuggestion{}
	g.mu.Lock()
	enabled := map[string]bool{}
	for _, a := range g.Accounts {
		if a.Enabled {
			enabled[a.ID] = true
		}
	}
	g.mu.Unlock()
	for id, r := range recs {
		if !enabled[id] || r.Limit <= 0 {
			continue
		}
		if cur, ok := out[r.Provider]; ok && cur.Limit >= r.Limit {
			continue
		}
		src := "الحد اللي OpenRouter بلّغ بيه للمفتاح ده (free_model_daily_requests)، المزود نفسه مش رقم من عندنا"
		if r.Free {
			src = "حد OpenRouter المجاني: المزود نفسه بلّغ بيه للمفتاح ده (is_free_tier وfree_model_daily_requests)، مش رقم من عندنا"
		}
		out[r.Provider] = limitSuggestion{Limit: r.Limit, Remaining: r.Remaining, CheckedAt: r.CheckedAt, Applied: own[r.Provider] == 0, Source: src}
	}
	return out
}

// effectiveLimits is the owner's numbers plus the suggestions that nobody overrode.
func (g *Gateway) effectiveLimits() (map[string]int, map[string]limitSuggestion) {
	own := map[string]int{}
	readJSON(g.sdLimitsPath(), &own)
	sug := g.suggestedLimits(own)
	eff := map[string]int{}
	for k, v := range own {
		eff[k] = v
	}
	for k, s := range sug {
		if s.Applied {
			eff[k] = s.Limit
		}
	}
	return eff, sug
}
