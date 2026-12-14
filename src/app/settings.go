package app

// App settings (separate from accounts/providers): PII redaction toggle and the
// opt-in semantic answer cache. Stored plain (no secrets) in data/settings.json.

import (
	"net/http"
	"strings"
	"time"
)

type appSettings struct {
	RedactPII    bool   `json:"redact_pii"`
	SemCache     bool   `json:"semantic_cache"`
	UsageCount   bool   `json:"usage_count"`
	NightMode    bool   `json:"night_mode"`
	NightStart   string `json:"night_start"` // "HH:MM" local; empty = always
	NightEnd     string `json:"night_end"`
	DebateMode   bool   `json:"debate_mode"`
	DailyReport  bool   `json:"daily_report"`
	AutoBackup   bool   `json:"auto_backup"`
	AutoBuild    bool   `json:"auto_build"`               // 100: build the project by itself when a run finishes
	FreeOnly     bool   `json:"free_only"`                // 192: مجاني بس، لكل المزودين مش OpenRouter لوحده
	DiagRepo     string `json:"diag_repo,omitempty"`      // owner/repo للتشخيص (private بس)
	DiagAutoSend bool   `json:"diag_auto_send,omitempty"` // opt-in بس
	DiagTokenEnc string `json:"diag_token_enc,omitempty"` // مشفر بمفتاح الجهاز، مش plaintext أبدا
	// GhSyncTokenEnc is a SEPARATE optional token the owner enters himself for
	// project import/export to GitHub. It is never shared with diagnostics.
	GhSyncTokenEnc string `json:"gh_sync_token_enc,omitempty"`
	// GatewayKeyEnc is the key other machines must send to use /v1/... . Loopback
	// (the app itself) stays open. Empty means remote clients are refused.
	GatewayKeyEnc string `json:"gateway_key_enc,omitempty"`
}

func defaultSettings() appSettings {
	// z241: الأصل إن البرنامج مايصرفش. المدفوع مايتنفذش غير لما المستخدم يفتحه بإيده.
	return appSettings{RedactPII: true, SemCache: false, UsageCount: true, AutoBuild: true, FreeOnly: true}
}

func (g *Gateway) loadSettings() {
	s := defaultSettings()
	_ = readJSON(g.P.Settings(), &s)
	g.settings = s
}

func (g *Gateway) registerSettings(mux *http.ServeMux) {
	mux.HandleFunc("/api/settings", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		if r.Method == "POST" {
			var in appSettings
			if !readJSONBody(w, r, &in) {
				return
			}
			g.settings = in
			if err := writeJSON(g.P.Settings(), g.settings); err != nil {
				writeErr(w, 500, err.Error())
				return
			}
		}
		jsonOut(w, g.settings)
	})
}

// ---- semantic answer cache (opt-in) ----

type semCacheEntry struct {
	Key    string          `json:"key"` // model + sorted token signature
	Model  string          `json:"model"`
	Tokens map[string]bool `json:"tokens"`
	Body   []byte          `json:"body"`
	At     time.Time       `json:"at"`
}

type semCacheStore struct {
	entries []semCacheEntry
	dirty   bool
}

func semCacheKey(model string, msgs []any) (string, map[string]bool) {
	var b strings.Builder
	for _, m := range msgs {
		if mm, ok := m.(map[string]any); ok {
			if s, ok := mm["content"].(string); ok {
				b.WriteString(s)
				b.WriteString("\n")
			}
		}
	}
	toks := tokens(b.String())
	var words []string
	for w := range toks {
		words = append(words, w)
	}
	// order-independent signature
	for i := 0; i < len(words); i++ {
		for j := i + 1; j < len(words); j++ {
			if words[j] < words[i] {
				words[i], words[j] = words[j], words[i]
			}
		}
	}
	return model + "|" + strings.Join(words, " "), toks
}

func jaccard(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for w := range a {
		if b[w] {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func (g *Gateway) cacheLookup(model string, msgs []any) ([]byte, bool) {
	g.semMu.Lock()
	defer g.semMu.Unlock()
	key, toks := semCacheKey(model, msgs)
	for i := len(g.semCache.entries) - 1; i >= 0; i-- {
		e := g.semCache.entries[i]
		if time.Since(e.At) > 24*time.Hour || e.Model != model {
			continue
		}
		if e.Key == key || jaccard(e.Tokens, toks) >= 0.92 {
			return e.Body, true
		}
	}
	return nil, false
}

func (g *Gateway) cacheStore(model string, msgs []any, body []byte) {
	g.semMu.Lock()
	defer g.semMu.Unlock()
	key, toks := semCacheKey(model, msgs)
	g.semCache.entries = append(g.semCache.entries, semCacheEntry{Key: key, Model: model, Tokens: toks, Body: body, At: g.now()})
	if len(g.semCache.entries) > 500 {
		g.semCache.entries = g.semCache.entries[len(g.semCache.entries)-500:]
	}
	g.semCache.dirty = true
}

func (g *Gateway) loadSemCache() {
	g.semMu.Lock()
	defer g.semMu.Unlock()
	_ = readJSON(g.P.SemCache(), &g.semCache.entries)
}

func (g *Gateway) saveSemCache() {
	g.semMu.Lock()
	if !g.semCache.dirty {
		g.semMu.Unlock()
		return
	}
	g.semCache.dirty = false
	entries := g.semCache.entries
	g.semMu.Unlock()
	_ = writeJSON(g.P.SemCache(), entries)
}

// freeOnlyOn is the free-only switch the model lists and discovery both read.
func (g *Gateway) freeOnlyOn() bool { return g.getSettings().FreeOnly }

func (g *Gateway) getSettings() appSettings {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.settings
}

// registerProviderTerms serves the owner-recorded terms registry: each
// provider's terms status, the source URL, and when it was checked. Values
// come from providers.json (owner-edited); the app never decides legality.
func (g *Gateway) registerProviderTerms(mux *http.ServeMux) {
	mux.HandleFunc("/api/provider/terms", func(w http.ResponseWriter, r *http.Request) {
		type row struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			Terms     string `json:"terms"`
			TermsURL  string `json:"terms_url,omitempty"`
			TermsDate string `json:"terms_date,omitempty"`
		}
		g.mu.Lock()
		out := make([]row, 0, len(g.Providers))
		for _, p := range g.Providers {
			out = append(out, row{p.ID, p.Name, p.Terms, p.TermsURL, p.TermsDate})
		}
		g.mu.Unlock()
		jsonOut(w, out)
	})
}
