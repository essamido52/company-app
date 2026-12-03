package app

// Per-project budget (quota). The numbers are the OWNER's own budget for a
// project, never a provider's limit: this file must not invent a limit for a
// provider that publishes none. Requests are counted exactly (every proxied
// call), tokens only from the usage numbers the provider itself returns, and
// only when a token budget is set (so the normal request path is untouched).

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type quotaRule struct {
	Project     string `json:"project"`
	MaxRequests int    `json:"max_requests"` // 0 = no request budget
	MaxTokens   int    `json:"max_tokens"`   // 0 = no token budget
	Period      string `json:"period"`       // "day" (default) or "total"
	UsedReq     int    `json:"used_requests"`
	UsedTokens  int    `json:"used_tokens"`
	Day         string `json:"day"` // the day the counters belong to
	Since       string `json:"since"`
}

type quotaStore struct {
	mu    sync.Mutex
	rules map[string]*quotaRule
	path  string
}

var (
	quotaMu    sync.Mutex
	quotaCache = map[string]*quotaStore{}
)

func (g *Gateway) quotaFile() string { return filepath.Join(g.P.Data(), "quotas.json") }

func (g *Gateway) quotaS() *quotaStore {
	quotaMu.Lock()
	defer quotaMu.Unlock()
	p := g.quotaFile()
	s := quotaCache[p]
	if s == nil {
		s = &quotaStore{rules: map[string]*quotaRule{}, path: p}
		if b, err := os.ReadFile(p); err == nil {
			var list []*quotaRule
			if json.Unmarshal(b, &list) == nil {
				for _, r := range list {
					if r != nil && projectNameRe.MatchString(r.Project) {
						s.rules[r.Project] = r
					}
				}
			}
		}
		quotaCache[p] = s
	}
	return s
}

// quotaSaveLocked writes the whole store; callers hold s.mu.
func (s *quotaStore) saveLocked() error {
	list := make([]*quotaRule, 0, len(s.rules))
	for _, r := range s.rules {
		list = append(list, r)
	}
	b, err := json.MarshalIndent(list, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(s.path, b, 0o644)
}

func quotaToday() string { return time.Now().Format("2006-01-02") }

// rollLocked starts a fresh day when the stored counters belong to an old one.
func (r *quotaRule) rollLocked() {
	if r.Period == "total" {
		return
	}
	t := quotaToday()
	if r.Day != t {
		r.Day, r.UsedReq, r.UsedTokens = t, 0, 0
	}
}

// quotaState is what the UI shows for one project.
type quotaState struct {
	Project     string `json:"project"`
	MaxRequests int    `json:"max_requests"`
	MaxTokens   int    `json:"max_tokens"`
	UsedReq     int    `json:"used_requests"`
	UsedTokens  int    `json:"used_tokens"`
	Period      string `json:"period"`
	Day         string `json:"day,omitempty"`
	Percent     int    `json:"percent"`
	Level       string `json:"level"` // ok / warn (80%) / full (100%)
	Message     string `json:"message,omitempty"`
}

// quotaDefaultProject is the budget a request falls under when it names no
// project: without it, leaving the header out would skip the counter entirely.
const quotaDefaultProject = "default"

// quotaFor returns the project's rule (nil when the project has no budget). A
// project with no rule of its own falls under the default rule, so inventing a
// name cannot open a hole in the owner's budget.
func (g *Gateway) quotaFor(project string) *quotaRule {
	return g.quotaRuleFor(project)
}

// quotaProject resolves the name a request is counted under: its own project when
// that project has a rule, otherwise the default project. Checking an invented
// name against the default rule is not enough, the request has to be counted
// against it too.
func (g *Gateway) quotaProject(project string) string {
	s := g.quotaS()
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.rules[project]; ok {
		return project
	}
	if _, ok := s.rules[quotaDefaultProject]; ok {
		return quotaDefaultProject
	}
	return project
}

func (g *Gateway) quotaRuleFor(project string) *quotaRule {
	if project == "" {
		return nil
	}
	s := g.quotaS()
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.rules[project]
	if r == nil && project != quotaDefaultProject {
		r = s.rules[quotaDefaultProject]
	}
	if r == nil {
		return nil
	}
	r.rollLocked()
	cp := *r
	return &cp
}

func quotaPct(used, max int) int {
	if max <= 0 {
		return 0
	}
	p := used * 100 / max
	if p > 100 {
		p = 100
	}
	return p
}

func (r *quotaRule) state() quotaState {
	st := quotaState{Project: r.Project, MaxRequests: r.MaxRequests, MaxTokens: r.MaxTokens,
		UsedReq: r.UsedReq, UsedTokens: r.UsedTokens, Period: r.Period, Day: r.Day}
	if st.Period == "" {
		st.Period = "day"
	}
	st.Percent = quotaPct(r.UsedReq, r.MaxRequests)
	if p := quotaPct(r.UsedTokens, r.MaxTokens); p > st.Percent {
		st.Percent = p
	}
	switch {
	case (r.MaxRequests > 0 && r.UsedReq >= r.MaxRequests) || (r.MaxTokens > 0 && r.UsedTokens >= r.MaxTokens):
		st.Level = "full"
		st.Message = "ميزانية المشروع خلصت (" + r.Project + "). التشغيل واقف لحد ما تزوّد الميزانية أو تصفّر العدّاد."
	case st.Percent >= 80:
		st.Level = "warn"
		st.Message = "المشروع " + r.Project + " وصل " + strconv.Itoa(st.Percent) + "% من ميزانيته."
	default:
		st.Level = "ok"
	}
	return st
}

// quotaBlock answers whether a request for this project may go out now.
func (g *Gateway) quotaBlock(project string) (bool, quotaState) {
	r := g.quotaRuleFor(g.quotaProject(project))
	if r == nil {
		return false, quotaState{}
	}
	st := r.state()
	if st.Level == "full" {
		return true, st
	}
	return false, st
}

// quotaAddRequest counts one proxied request. It returns the fresh state.
func (g *Gateway) quotaAddRequest(project string, tokens int) quotaState {
	project = g.quotaProject(project)
	s := g.quotaS()
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.rules[project]
	if r == nil {
		return quotaState{}
	}
	r.rollLocked()
	r.UsedReq++
	r.UsedTokens += tokens
	if r.Since == "" {
		r.Since = time.Now().Format(time.RFC3339)
	}
	st := r.state()
	s.saveLocked()
	return st
}

// quotaHasTokenBudget reports whether this project counts tokens at all. The
// proxy only reads the response body for token counting when this is true.
func (g *Gateway) quotaHasTokenBudget(project string) bool {
	r := g.quotaFor(project)
	return r != nil && r.MaxTokens > 0
}

// quotaAddTokens adds the token count the provider reported for one request.
func (g *Gateway) quotaAddTokens(project string, tokens int) {
	if tokens <= 0 {
		return
	}
	project = g.quotaProject(project)
	s := g.quotaS()
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.rules[project]
	if r == nil {
		return
	}
	r.rollLocked()
	r.UsedTokens += tokens
	s.saveLocked()
}

// quotaTokensFromBody reads the token count a provider itself reported.
func quotaTokensFromBody(b []byte) int {
	var out struct {
		Usage struct {
			TotalTokens int `json:"total_tokens"`
			Prompt      int `json:"prompt_tokens"`
			Completion  int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(b, &out) != nil {
		return 0
	}
	if out.Usage.TotalTokens > 0 {
		return out.Usage.TotalTokens
	}
	return out.Usage.Prompt + out.Usage.Completion
}

const quotaHelp = "الميزانية دي بتاعتك إنت لكل مشروع، مش حد من المزود: إحنا مابنخترعش حدود لمزود مش ناشرها. " +
	"الطلبات بتتعد بالظبط (كل طلب بيمر على البوابة). التوكنز بتتعد من أرقام المزود نفسه، ولو المزود مارجّعش أرقام توكنز الطلب بيتحسب في عدّاد الطلبات بس. " +
	"عند 80% بيطلع تحذير، وعند 100% الطلبات بتتقفل للمشروع ده لوحده والمشاريع التانية مابتتأثرش."

// registerQuota wires the budget endpoints.
func (g *Gateway) registerQuota(mux *http.ServeMux) {
	g.regAPI(mux, "/api/quota", func(w http.ResponseWriter, r *http.Request) {
		s := g.quotaS()
		s.mu.Lock()
		var out []quotaState
		for _, r := range s.rules {
			r.rollLocked()
			out = append(out, r.state())
		}
		s.mu.Unlock()
		jsonOut(w, map[string]any{"quotas": out, "help": quotaHelp})
	})
	g.regAPI(mux, "/api/quota/set", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			writeErr(w, 405, "POST only")
			return
		}
		var in struct {
			Project     string `json:"project"`
			MaxRequests int    `json:"max_requests"`
			MaxTokens   int    `json:"max_tokens"`
			Period      string `json:"period"`
		}
		if !readJSONBody(w, r, &in) || !g.okProject(w, in.Project) {
			return
		}
		if in.MaxRequests < 0 || in.MaxTokens < 0 {
			writeErr(w, 400, "الميزانية مش ممكن تكون بالسالب")
			return
		}
		period := strings.ToLower(strings.TrimSpace(in.Period))
		if period == "" {
			period = "day"
		}
		if period != "day" && period != "total" {
			writeErr(w, 400, "المدة لازم تكون day أو total")
			return
		}
		s := g.quotaS()
		s.mu.Lock()
		rule := s.rules[in.Project]
		if rule == nil {
			rule = &quotaRule{Project: in.Project, Day: quotaToday()}
			s.rules[in.Project] = rule
		}
		rule.MaxRequests, rule.MaxTokens, rule.Period = in.MaxRequests, in.MaxTokens, period
		rule.rollLocked()
		if rule.MaxRequests == 0 && rule.MaxTokens == 0 { // no budget at all: drop the rule
			delete(s.rules, in.Project)
		}
		st := rule.state()
		err := s.saveLocked()
		s.mu.Unlock()
		if err != nil {
			writeErr(w, 500, "حفظ الميزانية فشل: "+err.Error())
			return
		}
		jsonOut(w, map[string]any{"ok": "اتحفظت", "quota": st, "help": quotaHelp})
	})
	g.regAPI(mux, "/api/quota/reset", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			writeErr(w, 405, "POST only")
			return
		}
		var in struct{ Project string }
		if !readJSONBody(w, r, &in) || !g.okProject(w, in.Project) {
			return
		}
		s := g.quotaS()
		s.mu.Lock()
		rule := s.rules[in.Project]
		if rule == nil {
			s.mu.Unlock()
			jsonOut(w, map[string]any{"ok": "المشروع ده مكنش ليه ميزانية", "quota": quotaState{Project: in.Project}})
			return
		}
		rule.UsedReq, rule.UsedTokens, rule.Day = 0, 0, quotaToday()
		st := rule.state()
		s.saveLocked()
		s.mu.Unlock()
		jsonOut(w, map[string]any{"ok": "اتصفّر العدّاد", "quota": st})
	})
}

// quotaTokensFromStream reads the token count out of a streamed response. It
// takes the last usage object found, which is the one providers send at the end
// of the stream, and answers 0 when the provider reported none.
func quotaTokensFromStream(b []byte) int {
	total := 0
	for i := 0; i+7 <= len(b); i++ {
		if b[i] != '"' || string(b[i:i+7]) != `"usage"` {
			continue
		}
		j := i + 7
		for j < len(b) && (b[j] == ' ' || b[j] == ':' || b[j] == '\t') {
			j++
		}
		if j >= len(b) || b[j] != '{' {
			continue
		}
		// take the balanced object that follows
		depth := 0
		for k := j; k < len(b); k++ {
			switch b[k] {
			case '{':
				depth++
			case '}':
				depth--
			}
			if depth == 0 {
				if n := quotaTokensFromUsageObj(b[j : k+1]); n > 0 {
					total = n
				}
				break
			}
		}
	}
	return total
}

// quotaTokensFromUsageObj reads one usage object, the shape a streamed response
// carries inside a data line.
func quotaTokensFromUsageObj(b []byte) int {
	var out struct {
		TotalTokens int `json:"total_tokens"`
		Prompt      int `json:"prompt_tokens"`
		Completion  int `json:"completion_tokens"`
	}
	if json.Unmarshal(b, &out) != nil {
		return 0
	}
	if out.TotalTokens > 0 {
		return out.TotalTokens
	}
	return out.Prompt + out.Completion
}
