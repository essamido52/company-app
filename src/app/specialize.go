package app

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Stream 2, item 5: per-task-type model specialization.
// Request logs (gateway-*.jsonl) do not keep the prompt, so the task type cannot be read back
// from them. Type-specific learning therefore comes from outcomes recorded through
// /api/specialize/record (prompt is classified, only the type is stored, never the prompt text).
// The logs are used as a type-less baseline when a type has no recorded data yet.

var specMu sync.Mutex

type specEvent struct {
	Time  string `json:"time"`
	Type  string `json:"type"`
	Model string `json:"model"`
	OK    bool   `json:"ok"`
	Ms    int64  `json:"ms"`
}

type specRank struct {
	Model     string  `json:"model"`
	N         int     `json:"n"`
	OK        int     `json:"ok"`
	AvgMs     int64   `json:"avg_ms"`
	Score     float64 `json:"score"`
	Confident bool    `json:"confident"`
}

var specTypes = []string{"code", "translation", "analysis"}

var specWords = map[string][]string{
	"code":        {"```", "def ", "func ", "function ", "class ", "compile", "bug", "stack trace", "traceback", "import ", "sql", "regex", "python", "javascript", "golang", "refactor", "unit test", "kod", "كود", "برمج", "دالة", "باج", "اكتب برنامج", "سكربت", "خطأ برمجي"},
	"translation": {"translate", "translation", "ترجم", "ترجمة", "بالعربي", "بالانجليزي", "بالإنجليزي", "إلى العربية", "الى العربية", "إلى الإنجليزية", "to english", "to arabic", "into english", "into arabic", "في الفرنسية"},
	"analysis":    {"analy", "حلل", "تحليل", "compare", "قارن", "مقارنة", "summar", "لخص", "تلخيص", "evaluate", "pros and cons", "مميزات وعيوب", "trend", "اتجاه", "تقييم", "استنتج", "reason about", "implication"},
}

func classifyTask(prompt string) (string, map[string]int) {
	p := strings.ToLower(prompt)
	scores := map[string]int{}
	best, bs := "general", 0
	for _, t := range specTypes { // fixed order keeps ties deterministic
		n := 0
		for _, w := range specWords[t] {
			n += strings.Count(p, w)
		}
		scores[t] = n
		if n > bs {
			best, bs = t, n
		}
	}
	return best, scores
}

func (g *Gateway) specPath() string { return filepath.Join(g.P.Data(), "specialize.jsonl") }

func (g *Gateway) specAppend(e specEvent) error {
	specMu.Lock()
	defer specMu.Unlock()
	if _, err := os.Stat(g.P.Data()); err != nil {
		return err // never recreate a data dir that was removed (test cleanup, uninstall)
	}
	f, err := os.OpenFile(g.specPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	b, _ := json.Marshal(e)
	_, err = f.Write(append(b, '\n'))
	return err
}

func (g *Gateway) specLoad() []specEvent {
	specMu.Lock()
	defer specMu.Unlock()
	f, err := os.Open(g.specPath())
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []specEvent
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<16), 1<<20)
	for sc.Scan() {
		var e specEvent
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.Model != "" {
			out = append(out, e)
		}
	}
	return out
}

func rankEvents(ev []specEvent) []specRank {
	type acc struct {
		n, ok int
		ms    int64
	}
	m := map[string]*acc{}
	for _, e := range ev {
		a := m[e.Model]
		if a == nil {
			a = &acc{}
			m[e.Model] = a
		}
		a.n++
		if e.OK {
			a.ok++
			a.ms += e.Ms
		}
	}
	var out []specRank
	for model, a := range m {
		r := specRank{Model: model, N: a.n, OK: a.ok, Confident: a.n >= 3}
		if a.ok > 0 {
			r.AvgMs = a.ms / int64(a.ok)
		}
		pen := float64(r.AvgMs) / 10000
		if pen > 1 {
			pen = 1
		}
		r.Score = float64(a.ok+1)/float64(a.n+2) - 0.05*pen
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Model < out[j].Model
	})
	return out
}

// logBaseline reads the real request logs and builds a type-less success ranking per model.
func (g *Gateway) logBaseline() []specRank {
	ents, _ := os.ReadDir(g.P.Logs())
	var ev []specEvent
	for _, d := range ents {
		n := d.Name()
		if !strings.HasPrefix(n, "gateway-") || !strings.HasSuffix(n, ".jsonl") {
			continue
		}
		f, err := os.Open(filepath.Join(g.P.Logs(), n))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<16), 1<<20)
		for sc.Scan() {
			var e logEntry
			if json.Unmarshal(sc.Bytes(), &e) != nil {
				continue
			}
			for i, a := range e.Attempts {
				if a.Model == "" {
					continue
				}
				good := a.Status >= 200 && a.Status < 300
				se := specEvent{Type: "any", Model: a.Model, OK: good}
				if good && i == len(e.Attempts)-1 {
					se.Ms = e.Ms
				}
				ev = append(ev, se)
			}
		}
		f.Close()
	}
	return rankEvents(ev)
}

func validSpecType(t string) bool {
	return t == "general" || t == "code" || t == "translation" || t == "analysis"
}

func (g *Gateway) registerStream2Specialize(mux *http.ServeMux) {
	g.regAPI(mux, "/api/specialize/classify", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Prompt string `json:"prompt"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		t, sc := classifyTask(in.Prompt)
		jsonOut(w, map[string]any{"type": t, "scores": sc})
	})
	g.regAPI(mux, "/api/specialize/record", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Prompt string `json:"prompt"`
			Type   string `json:"type"`
			Model  string `json:"model"`
			OK     bool   `json:"ok"`
			Ms     int64  `json:"ms"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		if strings.TrimSpace(in.Model) == "" || len(in.Model) > 200 {
			writeErr(w, 400, "لازم اسم الموديل")
			return
		}
		t := in.Type
		if t == "" {
			t, _ = classifyTask(in.Prompt)
		}
		if !validSpecType(t) {
			writeErr(w, 400, "نوع المهمة غير معروف")
			return
		}
		if in.Ms < 0 {
			in.Ms = 0
		}
		if err := g.specAppend(specEvent{Time: g.now().Format(time.RFC3339), Type: t, Model: in.Model, OK: in.OK, Ms: in.Ms}); err != nil {
			writeErr(w, 500, "تعذر الحفظ")
			return
		}
		jsonOut(w, map[string]any{"ok": "تم", "type": t})
	})
	g.regAPI(mux, "/api/specialize/recommend", func(w http.ResponseWriter, r *http.Request) {
		t := r.URL.Query().Get("type")
		if t == "" {
			t, _ = classifyTask(r.URL.Query().Get("prompt"))
		}
		if !validSpecType(t) {
			writeErr(w, 400, "نوع المهمة غير معروف")
			return
		}
		var ev []specEvent
		for _, e := range g.specLoad() {
			if e.Type == t {
				ev = append(ev, e)
			}
		}
		ranks, source := rankEvents(ev), "recorded-outcomes"
		if len(ranks) == 0 {
			ranks, source = g.logBaseline(), "request-logs-baseline"
		}
		if ranks == nil {
			ranks = []specRank{}
		}
		best := ""
		for _, k := range ranks {
			if k.Confident || source != "recorded-outcomes" {
				best = k.Model
				break
			}
		}
		jsonOut(w, map[string]any{"type": t, "source": source, "best": best, "ranking": ranks})
	})
	g.regAPI(mux, "/api/specialize/stats", func(w http.ResponseWriter, r *http.Request) {
		by := map[string][]specEvent{}
		for _, e := range g.specLoad() {
			by[e.Type] = append(by[e.Type], e)
		}
		out := map[string]any{}
		for t, ev := range by {
			out[t] = map[string]any{"events": len(ev), "ranking": rankEvents(ev)}
		}
		jsonOut(w, map[string]any{"types": out})
	})
}
