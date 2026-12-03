package app

// C25: an estimate of the tokens a conversation uses against the model's limit.
// The estimate is a character heuristic, the limit comes from a small table that
// the user can override in data/model-limits.json, and the answer says so.

import (
	"net/http"
	"strings"
	"unicode"
)

type scContextMeter struct {
	Tokens    int     `json:"tokens"`
	Limit     int     `json:"limit"`
	Remaining int     `json:"remaining"`
	Percent   float64 `json:"percent"`
	Level     string  `json:"level"` // ok, near, over
	Model     string  `json:"model"`
	Source    string  `json:"limit_source"`
	Hint      string  `json:"hint,omitempty"`
}

// scEstimateTokens counts Arabic letters as ~2 per token and other letters as ~4
// per token, then adds one token per punctuation mark. It is an estimate.
func scEstimateTokens(s string) int {
	arabic, other, punct := 0, 0, 0
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Arabic, r):
			arabic++
		case unicode.IsSpace(r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			other++
		default:
			punct++
		}
	}
	tokens := (arabic+1)/2 + (other+3)/4 + punct
	return tokens
}

// scKnownLimits is a small table of context windows we are sure about. Anything
// not here falls back to the default and says it is a guess.
var scKnownLimits = []struct {
	Match string
	Limit int
}{
	{"gpt-4.1", 1000000},
	{"gpt-4o", 128000},
	{"gpt-4-turbo", 128000},
	{"gpt-3.5", 16385},
	{"o3", 200000},
	{"o4-mini", 200000},
	{"claude", 200000},
	{"gemini-2.5", 1000000},
	{"gemini-1.5", 1000000},
	{"llama-3", 128000},
	{"llama3", 8192},
	{"mixtral", 32768},
	{"deepseek", 64000},
	{"qwen", 32768},
	{"mistral", 32768},
}

const scLimitDefault = 32000

func scContextLimit(model string, overrides map[string]int) (int, string) {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return scLimitDefault, "default"
	}
	if overrides != nil {
		if v, ok := overrides[m]; ok && v > 0 {
			return v, "settings"
		}
	}
	for _, k := range scKnownLimits {
		if strings.Contains(m, k.Match) {
			return k.Limit, "table"
		}
	}
	return scLimitDefault, "default"
}

func scMeterFor(model string, tokens, limit int, source string) scContextMeter {
	m := scContextMeter{Tokens: tokens, Limit: limit, Model: model, Source: source}
	if limit <= 0 {
		limit = scLimitDefault
		m.Limit = limit
	}
	m.Remaining = limit - tokens
	if m.Remaining < 0 {
		m.Remaining = 0
	}
	m.Percent = float64(tokens) / float64(limit) * 100
	switch {
	case tokens > limit:
		m.Level = "over"
		m.Hint = "المحادثة عدّت حد الموديل. ابدأ محادثة جديدة أو اختصر السياق."
	case m.Percent >= 80:
		m.Level = "near"
		m.Hint = "قربت من حد الموديل. الأفضل تلخص أو تبدأ محادثة جديدة."
	default:
		m.Level = "ok"
	}
	return m
}

func (g *Gateway) handleContextMeter(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		jsonOut(w, map[string]any{"ok": true, "hint": "ابعت الموديل والرسايل في POST وهيرجع تقدير التوكنز مقابل حد الموديل."})
		return
	}
	var in struct {
		Model    string `json:"model"`
		Text     string `json:"text"`
		Messages []Msg  `json:"messages"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	var overrides map[string]int
	_ = readJSON(scDataFile(g, "model-limits.json"), &overrides)
	limit, source := scContextLimit(in.Model, overrides)
	tokens := scEstimateTokens(in.Text)
	for _, m := range in.Messages {
		tokens += scEstimateTokens(m.Role) + scEstimateTokens(m.Content) + 4
	}
	out := scMeterFor(in.Model, tokens, limit, source)
	res := map[string]any{"ok": true, "meter": out, "estimate": "التوكنز تقدير من عدد الحروف، مش عدّ دقيق من الموديل"}
	if source == "default" {
		res["hint"] = "حد الموديل ده مش معروف عندنا، فاستخدمنا " + scItoa(scLimitDefault) + " كتقدير. تقدر تحدد الحد في data/model-limits.json."
	}
	jsonOut(w, res)
}
