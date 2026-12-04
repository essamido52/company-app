package app

// A18 (group 1 #10, group 4 #8 in the build order): the real time every phase
// took, computed from the recorded events of the plan items. A phase's clock
// runs from the first event of any of its items to the last; items with no
// events are "لم تبدأ". Nothing is invented: no events means no timing.

import (
	"net/http"
	"sort"
	"time"
)

type phaseTiming struct {
	Phase      string `json:"phase"`
	Items      int    `json:"items"`
	Accepted   int    `json:"accepted"`
	First      string `json:"first,omitempty"`
	Last       string `json:"last,omitempty"`
	Minutes    int64  `json:"minutes"`
	EventCount int    `json:"events"`
}

func (g *Gateway) planTiming(project string) []phaseTiming {
	if g.Mem == nil {
		return nil
	}
	items, err := g.Mem.Ledger(project)
	if err != nil || len(items) == 0 {
		return nil
	}
	type span struct {
		first, last time.Time
		events      int
	}
	byItem := map[int]*span{}
	rows, err := g.Mem.DB.Query(`SELECT item, ts FROM events WHERE project=? AND item IS NOT NULL ORDER BY id`, project)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var n int
			var ts string
			if rows.Scan(&n, &ts) != nil {
				continue
			}
			t, err := time.Parse(time.RFC3339, ts)
			if err != nil {
				continue
			}
			s := byItem[n]
			if s == nil {
				s = &span{first: t, last: t}
				byItem[n] = s
			}
			if t.Before(s.first) {
				s.first = t
			}
			if t.After(s.last) {
				s.last = t
			}
			s.events++
		}
	}
	order := []string{}
	agg := map[string]*phaseTiming{}
	for _, it := range items {
		ph := it.Phase
		if ph == "" {
			ph = "بدون مرحلة"
		}
		p := agg[ph]
		if p == nil {
			p = &phaseTiming{Phase: ph}
			agg[ph] = p
			order = append(order, ph)
		}
		p.Items++
		if it.Status == "accepted" {
			p.Accepted++
		}
		if s := byItem[it.Num]; s != nil {
			p.EventCount += s.events
			if p.First == "" || s.first.Format(time.RFC3339) < p.First {
				p.First = s.first.Format(time.RFC3339)
			}
			if s.last.Format(time.RFC3339) > p.Last {
				p.Last = s.last.Format(time.RFC3339)
			}
		}
	}
	out := make([]phaseTiming, 0, len(order))
	for _, ph := range order {
		p := agg[ph]
		if p.First != "" {
			f, _ := time.Parse(time.RFC3339, p.First)
			l, _ := time.Parse(time.RFC3339, p.Last)
			p.Minutes = int64(l.Sub(f).Minutes())
		}
		out = append(out, *p)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Phase < out[j].Phase })
	return out
}

func (g *Gateway) registerPlanTiming(mux *http.ServeMux) {
	g.regAPI(mux, "/api/plan/timing", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("project")
		if !g.okProject(w, p) {
			return
		}
		t := g.planTiming(p)
		if t == nil {
			t = []phaseTiming{}
		}
		jsonOut(w, map[string]any{"ok": true, "project": p, "phases": t,
			"note": "الوقت محسوب من أول حدث لآخر حدث في كل مرحلة. مرحلة مابدأتش مالهاش وقت."})
	})
}
