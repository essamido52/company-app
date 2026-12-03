// Package fakeprovider is a local stand-in for OpenRouter (and any OpenAI-style
// provider). It speaks the same API shape: /v1/models with pricing, chat
// completions (plain and streaming), usage, OpenRouter-style error bodies and
// rate limits. It never talks to the network, needs no key and burns no quota.
//
// It answers the company's own prompts (intake, spec, plan, review, code) so a whole
// run can finish against it, and it can be told to misbehave: fail the first N code
// answers, rate-limit a key or a model, return 401/500, a non-JSON 200, or hang.
package fakeprovider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

const goMod = "=== FILE: go.mod ===\nmodule x\n\ngo 1.22\n=== END ===\n"

// GoodCode is a correct answer for the plan item "Add in calc.go".
const GoodCode = goMod + "=== FILE: calc.go ===\npackage x\n\n// Add returns a+b.\nfunc Add(a, b int) int {\n\treturn a + b\n}\n=== END ===\n=== FILE: calc_test.go ===\npackage x\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(2, 3) != 5 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n=== END ===\n"

// WrongCode compiles but its own test fails (Add subtracts).
const WrongCode = goMod + "=== FILE: calc.go ===\npackage x\n\n// Add returns a+b.\nfunc Add(a, b int) int {\n\treturn a - b\n}\n=== END ===\n=== FILE: calc_test.go ===\npackage x\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(2, 3) != 5 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n=== END ===\n"

// BrokenCode does not compile.
const BrokenCode = goMod + "=== FILE: calc.go ===\npackage x\n\nfunc Add(a, b int) int {\n\treturn a +\n}\n=== END ===\n"

// Config is the behaviour switchboard, changed live through POST /_fake/config.
type Config struct {
	Models        []string       `json:"models"`          // ids served by /v1/models
	GoodKeys      []string       `json:"good_keys"`       // empty = any non-empty key except "bad"
	FailCodeN     int            `json:"fail_code_n"`     // first N code answers do not compile
	FailMode      string         `json:"fail_mode"`       // "compile" (default) or "test"
	FailCodeModel string         `json:"fail_code_model"` // when set, only this model fails (else any)
	LimitKeyAfter map[string]int `json:"limit_key_after"` // key -> requests allowed before every call is 429
	LimitModel    map[string]int `json:"limit_model"`     // model -> HTTP status to return for it (429, 500, 401...)
	NonJSON200    bool           `json:"non_json_200"`    // answer 200 with an HTML body
	HangSeconds   int            `json:"hang_seconds"`    // sleep before answering
	RetryAfter    int            `json:"retry_after"`     // seconds in Retry-After on 429 (default 60)
	ReviewVerdict string         `json:"review_verdict"`  // default PASS
}

// Stats is what the tests read back.
type Stats struct {
	Total      int            `json:"total"`
	Chat       int            `json:"chat"`
	ModelsCall int            `json:"models_calls"`
	ByKey      map[string]int `json:"by_key"`
	ByModel    map[string]int `json:"by_model"`
	ByRole     map[string]int `json:"by_role"`
	Streamed   int            `json:"streamed"`
	Rejected   map[int]int    `json:"rejected"` // status -> count
	CodeCalls  int            `json:"code_calls"`
	LastModels []string       `json:"last_models"`     // model of the last 50 chat calls, oldest first
	Unknown    []string       `json:"unknown_prompts"` // first 200 chars of up to 8 prompts no role matched
}

type Server struct {
	mu    sync.Mutex
	cfg   Config
	st    Stats
	codeN int
	Now   func() time.Time
}

// DefaultModels covers every ladder band with real-looking names that the app's
// default tier rules rank, so a run on the fake behaves like a run on a real source.
func DefaultModels() []string {
	return []string{
		"deepseek/deepseek-v3:free", "qwen/qwen3-coder-480b:free", "moonshotai/kimi-k2:free", "z-ai/glm-4.5:free",
		"openai/gpt-oss-120b:free", "meta-llama/llama-3.3-70b-instruct:free", "mistralai/devstral-small:free",
		"google/gemma-3-27b-it:free", "qwen/qwen3-32b:free", "nvidia/nemotron-3-super-49b:free",
		"openai/gpt-oss-20b:free", "meta-llama/llama-3.2-3b-instruct:free",
	}
}

func New() *Server {
	s := &Server{Now: time.Now}
	s.Reset()
	return s
}

// Reset restores default behaviour and clears the counters.
func (s *Server) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = Config{Models: DefaultModels(), RetryAfter: 60, ReviewVerdict: "PASS"}
	s.st = Stats{ByKey: map[string]int{}, ByModel: map[string]int{}, ByRole: map[string]int{}, Rejected: map[int]int{}}
	s.codeN = 0
}

func (s *Server) Stats() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.st
	c.ByKey, c.ByModel, c.ByRole, c.Rejected = map[string]int{}, map[string]int{}, map[string]int{}, map[int]int{}
	for k, v := range s.st.ByKey {
		c.ByKey[k] = v
	}
	for k, v := range s.st.ByModel {
		c.ByModel[k] = v
	}
	for k, v := range s.st.ByRole {
		c.ByRole[k] = v
	}
	for k, v := range s.st.Rejected {
		c.Rejected[k] = v
	}
	c.LastModels = append([]string(nil), s.st.LastModels...)
	c.Unknown = append([]string(nil), s.st.Unknown...)
	return c
}

func (s *Server) SetConfig(f func(*Config)) {
	s.mu.Lock()
	f(&s.cfg)
	s.mu.Unlock()
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	models := func(w http.ResponseWriter, r *http.Request) { s.handleModels(w, r) }
	chat := func(w http.ResponseWriter, r *http.Request) { s.handleChat(w, r) }
	for _, base := range []string{"/v1", "/api/v1"} {
		mux.HandleFunc(base+"/models", models)
		mux.HandleFunc(base+"/chat/completions", chat)
	}
	mux.HandleFunc("/_fake/config", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			var c Config
			if json.NewDecoder(r.Body).Decode(&c) != nil {
				http.Error(w, "bad json", 400)
				return
			}
			s.mu.Lock()
			if len(c.Models) == 0 {
				c.Models = s.cfg.Models
			}
			if c.RetryAfter == 0 {
				c.RetryAfter = 60
			}
			if c.ReviewVerdict == "" {
				c.ReviewVerdict = "PASS"
			}
			s.cfg = c
			s.codeN = 0
			s.mu.Unlock()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		json.NewEncoder(w).Encode(s.cfg)
	})
	mux.HandleFunc("/_fake/stats", func(w http.ResponseWriter, r *http.Request) { json.NewEncoder(w).Encode(s.Stats()) })
	mux.HandleFunc("/_fake/reset", func(w http.ResponseWriter, r *http.Request) { s.Reset(); w.Write([]byte("ok")) })
	return mux
}

func (s *Server) fail(w http.ResponseWriter, code int, msg string) {
	s.mu.Lock()
	s.st.Rejected[code]++
	ra := s.cfg.RetryAfter
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if code == 429 {
		w.Header().Set("Retry-After", fmt.Sprint(ra))
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", fmt.Sprint(s.Now().Add(time.Duration(ra)*time.Second).UnixMilli()))
	}
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": code, "message": msg}})
}

func bearer(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

func (s *Server) keyOK(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if key == "" || key == "bad" {
		return false
	}
	if len(s.cfg.GoodKeys) == 0 {
		return true
	}
	for _, k := range s.cfg.GoodKeys {
		if k == key {
			return true
		}
	}
	return false
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.st.Total++
	s.st.ModelsCall++
	ms := append([]string(nil), s.cfg.Models...)
	s.mu.Unlock()
	if !s.keyOK(bearer(r)) {
		s.fail(w, 401, "No auth credentials found")
		return
	}
	var data []map[string]any
	for _, id := range ms {
		data = append(data, map[string]any{"id": id, "name": id, "context_length": 131072,
			"pricing":      map[string]string{"prompt": "0", "completion": "0"},
			"architecture": map[string]any{"modality": "text->text"}})
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"data": data})
}

type msg struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

func text(c any) string {
	switch v := c.(type) {
	case string:
		return v
	case []any:
		var b strings.Builder
		for _, p := range v {
			if m, ok := p.(map[string]any); ok {
				if t, ok := m["text"].(string); ok {
					b.WriteString(t)
				}
			}
		}
		return b.String()
	}
	return ""
}

// roleOf tells which part of the company is asking, from its system prompt.
func roleOf(msgs []msg) string {
	var sys string
	for _, m := range msgs {
		if m.Role == "system" {
			sys += text(m.Content) + "\n"
		}
	}
	switch {
	case strings.Contains(sys, "فريق استقبال"):
		return "intake"
	case strings.Contains(sys, "مواصفات مكتوبة"):
		return "spec"
	case strings.Contains(sys, "خطة تنفيذ"):
		return "plan"
	case strings.Contains(sys, "مراجع مستقل"):
		return "review"
	case strings.Contains(sys, "=== FILE:"):
		return "code"
	}
	return "other"
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		s.fail(w, 405, "POST only")
		return
	}
	var req struct {
		Model    string `json:"model"`
		Stream   bool   `json:"stream"`
		Messages []msg  `json:"messages"`
	}
	if json.NewDecoder(r.Body).Decode(&req) != nil {
		s.fail(w, 400, "bad json")
		return
	}
	key := bearer(r)
	s.mu.Lock()
	cfg := s.cfg
	s.st.Total++
	s.st.Chat++
	s.st.ByKey[key]++
	s.st.ByModel[req.Model]++
	s.st.LastModels = append(s.st.LastModels, req.Model)
	if len(s.st.LastModels) > 50 {
		s.st.LastModels = s.st.LastModels[1:]
	}
	n := s.st.ByKey[key]
	s.mu.Unlock()
	if cfg.HangSeconds > 0 {
		time.Sleep(time.Duration(cfg.HangSeconds) * time.Second)
	}
	if !s.keyOK(key) {
		s.fail(w, 401, "No auth credentials found")
		return
	}
	if lim, ok := cfg.LimitKeyAfter[key]; ok && n > lim {
		s.fail(w, 429, "Rate limit exceeded: free-models-per-day")
		return
	}
	if code, ok := cfg.LimitModel[req.Model]; ok && code != 0 {
		s.fail(w, code, fmt.Sprintf("forced %d for %s", code, req.Model))
		return
	}
	if cfg.NonJSON200 {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<html>not json</html>"))
		return
	}
	role := roleOf(req.Messages)
	if role == "other" {
		var all string
		for _, m := range req.Messages {
			all += "[" + m.Role + "] " + text(m.Content) + " "
		}
		r := []rune(all)
		if len(r) > 200 {
			r = r[:200]
		}
		s.mu.Lock()
		if len(s.st.Unknown) < 8 {
			s.st.Unknown = append(s.st.Unknown, string(r))
		}
		s.mu.Unlock()
	}
	reply := "تمام"
	s.mu.Lock()
	s.st.ByRole[role]++
	switch role {
	case "intake":
		reply = "فهمت. عايز آلة حاسبة بسيطة بدالة Add."
	case "spec":
		reply = "# مواصفات\nدالة Add تجمع رقمين."
	case "plan":
		reply = "# المرحلة 1\n## خطوة 1\n1. دالة Add في calc.go مع اختبار: Add(2,3)=5\n2. نفس الدالة Add موثقة بتعليق\n"
	case "review":
		reply = "VERDICT: " + cfg.ReviewVerdict
	case "code":
		reply = GoodCode
	}
	if role == "other" && looksLikeCodeRequest(req.Messages) {
		role = "code"
		s.st.ByRole["code"]++
		reply = GoodCode
	}
	if role == "code" {
		s.st.CodeCalls++
		s.codeN++
		if s.codeN <= cfg.FailCodeN && (cfg.FailCodeModel == "" || cfg.FailCodeModel == req.Model) {
			reply = BrokenCode
			if cfg.FailMode == "test" {
				reply = WrongCode
			}
		}
	}
	s.mu.Unlock()
	pt := 0
	for _, m := range req.Messages {
		pt += len(text(m.Content)) / 4
	}
	ct := len(reply) / 4
	usage := map[string]int{"prompt_tokens": pt, "completion_tokens": ct, "total_tokens": pt + ct}
	if req.Stream {
		s.mu.Lock()
		s.st.Streamed++
		s.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		runes := []rune(reply)
		for i := 0; i < len(runes); i += 40 {
			j := i + 40
			if j > len(runes) {
				j = len(runes)
			}
			b, _ := json.Marshal(map[string]any{"id": "gen-fake", "model": req.Model, "choices": []any{map[string]any{"index": 0, "delta": map[string]string{"content": string(runes[i:j])}}}})
			fmt.Fprintf(w, "data: %s\n\n", b)
			if fl != nil {
				fl.Flush()
			}
		}
		b, _ := json.Marshal(map[string]any{"id": "gen-fake", "model": req.Model, "choices": []any{map[string]any{"index": 0, "delta": map[string]string{}, "finish_reason": "stop"}}, "usage": usage})
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", b)
		if fl != nil {
			fl.Flush()
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"id": "gen-fake", "object": "chat.completion", "model": req.Model,
		"choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": reply}}},
		"usage":   usage})
}

// looksLikeCodeRequest: the builder's prompt asks for files in the === FILE === format.
func looksLikeCodeRequest(msgs []msg) bool {
	for _, m := range msgs {
		if strings.Contains(text(m.Content), "=== FILE:") {
			return true
		}
	}
	return false
}
