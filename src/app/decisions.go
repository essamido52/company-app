package app

// Decision log: every important decision the app or the owner makes gets one
// timestamped line with its reason, so Mo can always answer "ليه حصل كده؟".
// Append-only JSONL, never rewritten.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type decisionEntry struct {
	Time     string `json:"time"`
	Kind     string `json:"kind"` // spec, plan, rules, account, run, update, routing
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
	// z239: القرار بيتسجل للمشروع بتاعه، عشان يرجع للموديل في خطوات المشروع ده
	// بس. القرارات العامة (من غير مشروع) بتوصل لكل المشاريع.
	Project string `json:"project,omitempty"`
}

func (g *Gateway) logDecision(kind, decision, reason string) {
	g.logDecisionFor("", kind, decision, reason)
}

// logDecisionFor نفس السجل بس مربوط بمشروع، فالقرار بيرجع لصاحب المشروع بس.
func (g *Gateway) logDecisionFor(project, kind, decision, reason string) {
	e := decisionEntry{Time: g.now().Format("2006-01-02 15:04:05"), Kind: kind, Decision: decision, Reason: reason, Project: project}
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	os.MkdirAll(g.P.Data(), 0o755)
	f, err := os.OpenFile(filepath.Join(g.P.Data(), "decisions.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(b, '\n'))
}

func (g *Gateway) handleDecisions(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"items": []decisionEntry{}}
	b, err := os.ReadFile(filepath.Join(g.P.Data(), "decisions.jsonl"))
	if err != nil {
		jsonOut(w, out)
		return
	}
	var items []decisionEntry
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		var e decisionEntry
		if json.Unmarshal([]byte(line), &e) == nil {
			items = append(items, e)
		}
	}
	// newest first, cap the page
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i]
	}
	if len(items) > 200 {
		items = items[:200]
	}
	out["items"] = items
	jsonOut(w, out)
}

// decisionsContext: آخر قرارات المشروع (والقرارات العامة) كنص بيتحط في البرومبت.
// البند (6): القرار كان بيتسجل للمستخدم ومابيرجعش للموديل، فالموديل بيعيد نفس
// القرار من الأول في كل خطوة. الحد الأعلى صغير بقصد: ذاكرة القرار مش أرشيف.
func (g *Gateway) decisionsContext(project string, max int) string {
	if max <= 0 {
		max = 8
	}
	b, err := os.ReadFile(filepath.Join(g.P.Data(), "decisions.jsonl"))
	if err != nil {
		return ""
	}
	var picked []decisionEntry
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		var e decisionEntry
		if json.Unmarshal([]byte(line), &e) != nil {
			continue
		}
		if e.Project != "" && e.Project != project {
			continue
		}
		picked = append(picked, e)
	}
	if len(picked) == 0 {
		return ""
	}
	if len(picked) > max {
		picked = picked[len(picked)-max:]
	}
	var out strings.Builder
	out.WriteString("\n\nقرارات متاخدة قبل كده في المشروع ده (التزم بيها، وماتنقضهاش من غير سبب مكتوب):\n")
	for _, e := range picked {
		out.WriteString("- [" + e.Kind + "] " + e.Decision)
		if e.Reason != "" {
			out.WriteString(" — " + e.Reason)
		}
		out.WriteString("\n")
	}
	return out.String()
}
