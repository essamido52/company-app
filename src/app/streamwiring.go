package app

// Stream 1 integration: wires the stream-2 pieces into the live request path so
// they are not just endpoints nobody calls.
//   5  specialization: every real request records its outcome by task type, and
//      the best model for that type is preferred inside the same tier.
//   29 offline queue: when every attempt failed because there is no internet, a
//      non-streaming request is queued instead of thrown away.

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"
)

// promptText joins the user/system text of a chat request (capped) for task typing.
func promptText(req map[string]any) string {
	msgs, ok := req["messages"].([]any)
	if !ok {
		return ""
	}
	var b strings.Builder
	for _, m := range msgs {
		mm, ok := m.(map[string]any)
		if !ok {
			continue
		}
		if s, ok := mm["content"].(string); ok {
			b.WriteString(s)
			b.WriteString("\n")
		}
		if b.Len() > 4000 {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

// recordSpec stores the real outcome of one request for per-task-type learning.
// Only the task type and the model are stored, never the prompt text.
func (g *Gateway) recordSpec(prompt, model string, ok bool, ms int64) {
	if model == "" {
		return
	}
	t, _ := classifyTask(prompt)
	if !validSpecType(t) {
		return
	}
	_ = g.specAppend(specEvent{Time: g.now().Format(time.RFC3339), Type: t, Model: model, OK: ok, Ms: ms})
}

// applySpecialization reorders candidates inside the same tier so the model that
// does best on this kind of task comes first. Tier order itself never changes.
func (g *Gateway) applySpecialization(prompt string, cs []candidate) []candidate {
	if prompt == "" || len(cs) < 2 {
		return cs
	}
	t, _ := classifyTask(prompt)
	if !validSpecType(t) {
		return cs
	}
	var ev []specEvent
	for _, e := range g.specLoad() {
		if e.Type == t {
			ev = append(ev, e)
		}
	}
	ranks := rankEvents(ev)
	if len(ranks) == 0 {
		ranks = g.logBaseline()
	}
	if len(ranks) == 0 {
		return cs
	}
	pos := map[string]int{}
	for i, r := range ranks {
		pos[r.Model] = i
	}
	out := append([]candidate(nil), cs...)
	sort.SliceStable(out, func(i, j int) bool {
		ti, tj := out[i].Tier/1000000, out[j].Tier/1000000
		if ti != tj {
			return ti < tj // tier always wins
		}
		pi, oki := pos[out[i].Model]
		pj, okj := pos[out[j].Model]
		if oki && okj {
			return pi < pj
		}
		if oki != okj {
			return oki // a model with real results for this type goes first
		}
		return false
	})
	return out
}

// queueIfOffline parks a non-streaming request when nothing could be reached
// because the machine has no internet. Returns true when it queued the request.
func (g *Gateway) queueIfOffline(w http.ResponseWriter, path string, body []byte, tried []attemptLog, stream bool) bool {
	if stream || len(tried) == 0 {
		return false
	}
	for _, a := range tried {
		if a.Reason != "network" {
			return false // something answered: not an internet problem
		}
	}
	if g.isOnline() {
		return false
	}
	it, err := g.queueAdd(path, json.RawMessage(body))
	if err != nil {
		return false
	}
	w.Header().Set("X-Gateway-Queued", "1")
	jsonOut(w, map[string]any{
		"queued": true, "id": it.ID,
		"note": "مفيش إنترنت دلوقتي. الطلب محفوظ في الطابور وهيتنفذ لوحده أول ما الاتصال يرجع.",
	})
	return true
}
