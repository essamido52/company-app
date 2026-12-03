package app

// Stream E1: prompt evals (inspired by promptfoo, native, no network of its own).
// A suite is a list of cases (input + expected text or condition). It runs on
// one or more models through the LLM function and reports pass/fail per model.
// Every run is appended to data/evals.jsonl.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var peMu sync.Mutex

// PromptEvalCase is one test: an input and the conditions the answer must meet.
type PromptEvalCase struct {
	Name        string   `json:"name"`
	Input       string   `json:"input"`
	Contains    []string `json:"contains,omitempty"`     // every text must appear (case-insensitive)
	NotContains []string `json:"not_contains,omitempty"` // none may appear
	Regex       string   `json:"regex,omitempty"`        // answer must match
	MinLen      int      `json:"min_len,omitempty"`
	MaxLen      int      `json:"max_len,omitempty"`
}

type PromptEvalSuite struct {
	Name   string           `json:"name"`
	Models []string         `json:"models"`
	Cases  []PromptEvalCase `json:"cases"`
}

type PromptEvalCaseResult struct {
	Case   string `json:"case"`
	Pass   bool   `json:"pass"`
	Reason string `json:"reason,omitempty"`
	Answer string `json:"answer,omitempty"`
	Error  string `json:"error,omitempty"`
}

type PromptEvalModelResult struct {
	Model   string                 `json:"model"`
	Used    string                 `json:"used,omitempty"`
	Passed  int                    `json:"passed"`
	Failed  int                    `json:"failed"`
	Results []PromptEvalCaseResult `json:"results"`
}

type PromptEvalRun struct {
	Time   string                  `json:"time"`
	Suite  string                  `json:"suite"`
	Models []PromptEvalModelResult `json:"models"`
}

// peCheck decides pass/fail for one answer. The reason is in Egyptian Arabic.
func peCheck(c PromptEvalCase, ans string) (bool, string) {
	low := strings.ToLower(ans)
	for _, s := range c.Contains {
		if !strings.Contains(low, strings.ToLower(s)) {
			return false, "الرد مفيهوش: " + s
		}
	}
	for _, s := range c.NotContains {
		if s != "" && strings.Contains(low, strings.ToLower(s)) {
			return false, "الرد فيه حاجة ممنوعة: " + s
		}
	}
	if c.Regex != "" {
		re, err := regexp.Compile(c.Regex)
		if err != nil {
			return false, "الـ regex غلط: " + err.Error()
		}
		if !re.MatchString(ans) {
			return false, "الرد مش مطابق للـ regex"
		}
	}
	if c.MinLen > 0 && len([]rune(ans)) < c.MinLen {
		return false, "الرد أقصر من " + strconv.Itoa(c.MinLen)
	}
	if c.MaxLen > 0 && len([]rune(ans)) > c.MaxLen {
		return false, "الرد أطول من " + strconv.Itoa(c.MaxLen)
	}
	return true, ""
}

// runPromptEval runs the suite on each model with the given LLM and logs it.
func (g *Gateway) runPromptEval(ctx context.Context, llm LLM, s PromptEvalSuite) PromptEvalRun {
	run := PromptEvalRun{Time: time.Now().UTC().Format(time.RFC3339), Suite: s.Name}
	for _, m := range s.Models {
		mr := PromptEvalModelResult{Model: m, Results: []PromptEvalCaseResult{}}
		for i, c := range s.Cases {
			name := c.Name
			if name == "" {
				name = "case " + strconv.Itoa(i+1)
			}
			r := PromptEvalCaseResult{Case: name}
			ans, used, err := llm(ctx, m, "", []Msg{{Role: "user", Content: c.Input}})
			if err != nil {
				r.Error = err.Error()
				r.Reason = "الموديل مردّش"
			} else {
				if used != "" {
					mr.Used = used
				}
				r.Answer = ans
				r.Pass, r.Reason = peCheck(c, ans)
			}
			if r.Pass {
				mr.Passed++
			} else {
				mr.Failed++
			}
			mr.Results = append(mr.Results, r)
		}
		run.Models = append(run.Models, mr)
	}
	g.peAppend(run)
	return run
}

func (g *Gateway) evalsPath() string { return filepath.Join(g.P.Data(), "evals.jsonl") }

func (g *Gateway) peAppend(run PromptEvalRun) {
	peMu.Lock()
	defer peMu.Unlock()
	b, _ := json.Marshal(run)
	if err := os.MkdirAll(g.P.Data(), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(g.evalsPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(b, '\n'))
}

// peRead returns the last n runs, newest first.
func (g *Gateway) peRead(n int) []PromptEvalRun {
	peMu.Lock()
	defer peMu.Unlock()
	b, _ := os.ReadFile(g.evalsPath())
	var out []PromptEvalRun
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	for i := len(lines) - 1; i >= 0 && len(out) < n; i-- {
		var r PromptEvalRun
		if json.Unmarshal([]byte(lines[i]), &r) == nil && r.Time != "" {
			out = append(out, r)
		}
	}
	return out
}

func streamEJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

// peFakeLLM is a test hook (a fake upstream); nil in production.
var peFakeLLM LLM

// peLLM picks the real gateway LLM unless a test set the fake.
func (g *Gateway) peLLM() LLM {
	if peFakeLLM != nil {
		return peFakeLLM
	}
	return g.chatLLM
}

func (g *Gateway) registerStreamE(mux *http.ServeMux) {
	g.regAPI(mux, "/api/evals", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if n <= 0 || n > 200 {
			n = 20
		}
		runs := g.peRead(n)
		if runs == nil {
			runs = []PromptEvalRun{}
		}
		streamEJSON(w, 200, map[string]any{"runs": runs, "note": "لسه مفيش تشغيلات، ابعت suite على /api/evals/run"})
	})
	g.regAPI(mux, "/api/evals/run", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			streamEJSON(w, 405, map[string]any{"error": "POST بس"})
			return
		}
		var s PromptEvalSuite
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&s); err != nil || len(s.Cases) == 0 || len(s.Models) == 0 {
			streamEJSON(w, 400, map[string]any{"error": "محتاج models و cases في الـ suite"})
			return
		}
		streamEJSON(w, 200, g.runPromptEval(r.Context(), g.peLLM(), s))
	})
	g.registerProjectGraph(mux)
	g.registerTracing(mux)
	g.registerPromptCompress(mux)
}
