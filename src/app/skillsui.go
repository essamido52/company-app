package app

// Stream A: extra backend endpoints for the skills UI, compression stats and
// the offline queue summary. Read-mostly aggregation over existing helpers.

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type skillsKindSaving struct {
	Kind  string `json:"kind"`
	Saved int    `json:"saved"`
}

func (g *Gateway) registerSkillsUI(mux *http.ServeMux) {
	// 1. one skill: data, text, risk and whether it is on.
	g.regAPI(mux, "/api/skills/detail", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimSpace(r.URL.Query().Get("name"))
		if name == "" {
			jsonOut(w, map[string]any{"found": false, "hint": "اكتب اسم المهارة (name) عشان تشوف تفاصيلها"})
			return
		}
		for _, s := range g.skillsLoadIndex() {
			if s.Name != name {
				continue
			}
			body := g.skillBody(s)
			truncated := false
			if len(body) > 12000 {
				body, truncated = utf8clip(body, 12000), true
			}
			risk := skillRisk(body)
			jsonOut(w, map[string]any{"found": true, "skill": s, "body": body, "truncated": truncated,
				"risk": risk, "has_risk": risk != "", "enabled": s.Enabled, "reviewed": s.Reviewed})
			return
		}
		w.WriteHeader(404)
		jsonOut(w, map[string]any{"found": false, "hint": "مفيش مهارة بالاسم ده. راجع القائمة في مكتبة المهارات (Skills library)"})
	})

	// 2. collections with counts.
	g.regAPI(mux, "/api/skills/collections", func(w http.ResponseWriter, r *http.Request) {
		type coll struct {
			Name    string `json:"name"`
			Skills  int    `json:"skills"`
			Enabled int    `json:"enabled"`
			Risky   int    `json:"risky"`
		}
		idx := map[string]*coll{}
		for _, s := range g.skillsLoadIndex() {
			c := idx[s.Collection]
			if c == nil {
				c = &coll{Name: s.Collection}
				idx[s.Collection] = c
			}
			c.Skills++
			if s.Enabled {
				c.Enabled++
			}
			if s.Risk != "" || skillRisk(g.skillBody(s)) != "" {
				c.Risky++
			}
		}
		out := make([]coll, 0, len(idx))
		for _, c := range idx {
			out = append(out, *c)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
		res := map[string]any{"collections": out, "count": len(out)}
		if len(out) == 0 {
			res["hint"] = "لسه مفيش مجموعات مهارات. استورد مجموعة من Skills library الأول"
		}
		jsonOut(w, res)
	})

	// 3. toggle one skill by name, always marks it reviewed.
	g.regAPI(mux, "/api/skills/toggle-name", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			writeErr(w, 405, "POST only")
			return
		}
		var in struct {
			Name    string `json:"name"`
			Enabled bool   `json:"enabled"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		in.Name = strings.TrimSpace(in.Name)
		if in.Name == "" {
			writeErr(w, 400, "لازم اسم المهارة (name)")
			return
		}
		items := g.skillsLoadIndex()
		for i := range items {
			if items[i].Name != in.Name {
				continue
			}
			items[i].Enabled = in.Enabled
			items[i].Reviewed = true
			if err := g.skillsSaveIndex(items); err != nil {
				writeErr(w, 500, "تعذر الحفظ")
				return
			}
			g.logDecision("skills", "تبديل مهارة: "+in.Name, "enabled="+strconv.FormatBool(in.Enabled))
			msg := "المهارة اتفعلت"
			if !in.Enabled {
				msg = "المهارة اتوقفت"
			}
			jsonOut(w, map[string]any{"ok": msg, "name": in.Name, "enabled": in.Enabled, "reviewed": true})
			return
		}
		writeErr(w, 404, "مفيش مهارة بالاسم ده")
	})

	// 4. compression stats plus top kinds and average per run.
	g.regAPI(mux, "/api/compress/stats/extended", func(w http.ResponseWriter, r *http.Request) {
		st := g.compressStats()
		runs, _ := st["runs"].(int)
		saved, _ := st["saved"].(int)
		var kinds []skillsKindSaving
		if m, ok := st["by_kind"].(map[string]int); ok {
			for k, v := range m {
				kinds = append(kinds, skillsKindSaving{Kind: k, Saved: v})
			}
		}
		sort.Slice(kinds, func(i, j int) bool {
			if kinds[i].Saved != kinds[j].Saved {
				return kinds[i].Saved > kinds[j].Saved
			}
			return kinds[i].Kind < kinds[j].Kind
		})
		if len(kinds) > 5 {
			kinds = kinds[:5]
		}
		if kinds == nil {
			kinds = []skillsKindSaving{}
		}
		avg := 0.0
		if runs > 0 {
			avg = float64(saved) / float64(runs)
		}
		out := map[string]any{}
		for k, v := range st {
			out[k] = v
		}
		out["top_kinds"] = kinds
		out["avg_saved_per_run"] = avg
		if runs == 0 {
			out["hint"] = "لسه مفيش عمليات ضغط اتسجلت. الأرقام هتظهر بعد أول نتيجة أداة اتضغطت"
		}
		jsonOut(w, out)
	})

	// 5. queue summary with the age of the oldest waiting item.
	g.regAPI(mux, "/api/queue/summary", func(w http.ResponseWriter, r *http.Request) {
		queueMu.Lock()
		items := g.queueLoadLocked()
		queueMu.Unlock()
		counts := map[string]int{}
		var oldest time.Time
		for _, it := range items {
			counts[it.Status]++
			if it.Status != "queued" {
				continue
			}
			if t, err := time.Parse(time.RFC3339, it.Created); err == nil && (oldest.IsZero() || t.Before(oldest)) {
				oldest = t
			}
		}
		res := map[string]any{"online": g.isOnline(), "counts": counts, "oldest_waiting_minutes": 0}
		if !oldest.IsZero() {
			m := int(g.now().Sub(oldest).Minutes())
			if m < 0 {
				m = 0
			}
			res["oldest_waiting_minutes"] = m
		} else {
			res["hint"] = "مفيش طلبات مستنية في الطابور (Queue)"
		}
		jsonOut(w, res)
	})
}
