package app

// Stream 5 / item 14: live A/B comparison.
//
// Two models answer the same prompt through the gateway's own proxy, so each
// side gets the real path (candidate picking, failover, limits, rules, logging)
// that a normal request gets. The two calls run one after the other on purpose:
// running them at the same moment makes them compete for the same account
// limit, and then the timing tells you nothing. A side that fails is recorded
// as failed, never filled with a placeholder.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// abSideTimeout caps one side. The proxy has its own 240s per-attempt limit;
// this one keeps a comparison from hanging the request forever.
const abSideTimeout = 90 * time.Second

// abSide is what one model really answered, or why it did not.
type abSide struct {
	Requested string `json:"requested"` // the name that was asked for ("auto", "groq|llama-3.3-70b", ...)
	Used      string `json:"used,omitempty"`
	Text      string `json:"text"`
	Ms        int64  `json:"ms"`
	Runes     int    `json:"runes"`
	Words     int    `json:"words"`
	Error     string `json:"error,omitempty"`
}

// abRecord is one saved comparison.
type abRecord struct {
	Time       string  `json:"time"`
	Project    string  `json:"project,omitempty"`
	Prompt     string  `json:"prompt"`
	A          abSide  `json:"a"`
	B          abSide  `json:"b"`
	Similarity float64 `json:"similarity"` // word overlap of the two answers, 0..1
	Verdict    string  `json:"verdict"`    // one neutral line Mo can read
	SemCache   bool    `json:"semantic_cache"`
}

var abWordRe = regexp.MustCompile(`[\p{L}\p{N}]+`)

func abTokens(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range abWordRe.FindAllString(strings.ToLower(s), -1) {
		out[w] = true
	}
	return out
}

func abWordCount(s string) int { return len(abWordRe.FindAllString(s, -1)) }

func (g *Gateway) abPath() string { return filepath.Join(g.P.Data(), "abtests.jsonl") }

// runABSide sends the prompt to one model through the gateway proxy.
func (g *Gateway) runABSide(ctx context.Context, project, model, prompt, system string) abSide {
	side := abSide{Requested: model}
	var msgs []Msg
	if strings.TrimSpace(system) != "" {
		msgs = append(msgs, Msg{Role: "system", Content: system})
	}
	msgs = append(msgs, Msg{Role: "user", Content: prompt})
	c, cancel := context.WithTimeout(ctx, abSideTimeout)
	defer cancel()
	start := time.Now()
	text, used, err := g.chatLLM(c, model, project, msgs)
	side.Ms = time.Since(start).Milliseconds()
	if err != nil {
		side.Error = err.Error()
		return side
	}
	side.Used = used
	side.Text = text
	side.Runes = len([]rune(text))
	side.Words = abWordCount(text)
	return side
}

// abVerdict says what actually happened, including "no comparison possible".
func abVerdict(a, b abSide, sim float64) string {
	if a.Error != "" && b.Error != "" {
		return "الاتنين فشلوا، مفيش مقارنة تتعمل دلوقتي: A " + a.Error + " / B " + b.Error
	}
	if a.Error != "" {
		return "B رد وA فشل (" + a.Error + ")"
	}
	if b.Error != "" {
		return "A رد وB فشل (" + b.Error + ")"
	}
	fast, slow := "A", "B"
	fastMs, slowMs := a.Ms, b.Ms
	if b.Ms < a.Ms {
		fast, slow, fastMs, slowMs = "B", "A", b.Ms, a.Ms
	}
	s := fast + " أسرع من " + slow + " (" + strconv.FormatInt(fastMs, 10) + "ms ضد " + strconv.FormatInt(slowMs, 10) + "ms)، وA كتب " +
		strconv.Itoa(a.Runes) + " حرف وB كتب " + strconv.Itoa(b.Runes) + " حرف"
	pct := int(sim*100 + 0.5)
	switch {
	case sim >= 0.7:
		s += "، والردود قريبة من بعض (" + strconv.Itoa(pct) + "% كلمات مشتركة)"
	case sim >= 0.3:
		s += "، والردود مختلفة شوية (" + strconv.Itoa(pct) + "% كلمات مشتركة)"
	default:
		s += "، والردود مختلفة خالص (" + strconv.Itoa(pct) + "% كلمات مشتركة)"
	}
	return s + ". السرعة لوحدها مش مقياس جودة، بص على الردين واختار."
}

// runAB runs both sides and builds the record. Nothing is saved here.
func (g *Gateway) runAB(ctx context.Context, project, prompt, modelA, modelB, system string) abRecord {
	rec := abRecord{
		Time:     g.now().Format("2006-01-02 15:04:05"),
		Project:  project,
		Prompt:   trunc(prompt, 2000),
		SemCache: g.getSettings().SemCache,
	}
	rec.A = g.runABSide(ctx, project, modelA, prompt, system)
	rec.B = g.runABSide(ctx, project, modelB, prompt, system)
	if rec.A.Error == "" && rec.B.Error == "" {
		rec.Similarity = jaccard(abTokens(rec.A.Text), abTokens(rec.B.Text))
	}
	rec.Verdict = abVerdict(rec.A, rec.B, rec.Similarity)
	return rec
}

func (g *Gateway) saveAB(rec abRecord) error {
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(g.P.Data(), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(g.abPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}

// abHistory returns saved comparisons, newest first.
func (g *Gateway) abHistory(project string, limit int) []abRecord {
	out := []abRecord{}
	b, err := os.ReadFile(g.abPath())
	if err != nil {
		return out
	}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var r abRecord
		if json.Unmarshal([]byte(line), &r) == nil && (project == "" || r.Project == project) {
			out = append(out, r)
		}
	}
	// file order is oldest first; flip to newest first
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// POST /api/ab/run {project, prompt, model_a, model_b, system}
func (g *Gateway) handleABRun(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Project string `json:"project"`
		Prompt  string `json:"prompt"`
		ModelA  string `json:"model_a"`
		ModelB  string `json:"model_b"`
		System  string `json:"system"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	in.Prompt = strings.TrimSpace(in.Prompt)
	if in.Prompt == "" {
		writeErr(w, 400, "اكتب الطلب اللي عايز تقارن عليه")
		return
	}
	if in.Project != "" && !projectNameRe.MatchString(in.Project) {
		writeErr(w, 400, "اسم المشروع غير سليم (حروف إنجليزي وأرقام وشرطة بس)")
		return
	}
	if strings.TrimSpace(in.ModelA) == "" {
		in.ModelA = "auto"
	}
	if strings.TrimSpace(in.ModelB) == "" {
		in.ModelB = "auto-light"
	}
	rec := g.runAB(r.Context(), in.Project, in.Prompt, in.ModelA, in.ModelB, in.System)
	out := map[string]any{"record": rec}
	if err := g.saveAB(rec); err != nil {
		out["saved"] = false
		out["save_error"] = "حفظ المقارنة فشل: " + err.Error()
		jsonOut(w, out)
		return
	}
	out["saved"] = true
	g.logDecision("ab", "مقارنة A/B: "+rec.A.Requested+" ضد "+rec.B.Requested, rec.Verdict)
	jsonOut(w, out)
}

// GET /api/ab/list?project=&limit=
func (g *Gateway) handleABList(w http.ResponseWriter, r *http.Request) {
	project := r.URL.Query().Get("project")
	if project != "" && !projectNameRe.MatchString(project) {
		writeErr(w, 400, "اسم المشروع غير سليم")
		return
	}
	limit := 20
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > 50 {
		limit = 50
	}
	items := g.abHistory(project, limit)
	jsonOut(w, map[string]any{"items": items, "count": len(items)})
}

type abModelRow struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Tier     int    `json:"tier"`
}

// GET /api/ab/models returns the models the gateway can really use right now,
// so the UI offers real choices instead of a typed guess.
func (g *Gateway) handleABModels(w http.ResponseWriter, r *http.Request) {
	rows := []abModelRow{}
	g.mu.Lock()
	provs := append([]Provider(nil), g.Providers...)
	g.mu.Unlock()
	for _, p := range provs {
		if !p.Enabled || len(g.usableAccounts(p)) == 0 {
			continue
		}
		g.mu.Lock()
		ms := append([]string(nil), g.Models[p.ID]...)
		g.mu.Unlock()
		for _, m := range ms {
			t := g.tierOf(m)
			if t < 0 { // paid model, never offered
				continue
			}
			rows = append(rows, abModelRow{ID: p.ID + "|" + m, Provider: p.ID, Model: m, Tier: t})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Tier != rows[j].Tier {
			return rows[i].Tier < rows[j].Tier
		}
		if rows[i].Provider != rows[j].Provider {
			return rows[i].Provider < rows[j].Provider
		}
		return rows[i].Model < rows[j].Model
	})
	if len(rows) > 300 {
		rows = rows[:300]
	}
	jsonOut(w, map[string]any{"items": rows, "count": len(rows)})
}
