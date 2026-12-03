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
}

func (g *Gateway) logDecision(kind, decision, reason string) {
	e := decisionEntry{Time: g.now().Format("2006-01-02 15:04:05"), Kind: kind, Decision: decision, Reason: reason}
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
