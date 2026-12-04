package app

// A18 (group 1 #28, order item 2): a satisfaction rating after a task. One tap
// (1-5) with an optional short note, saved locally in data/ratings.json and
// summarised on the home page. Nothing leaves the machine: it is for the owner
// to see how the company is doing, not telemetry.

import (
	"net/http"
	"strings"
	"time"
)

type scRating struct {
	Project string `json:"project"`
	Item    int    `json:"item,omitempty"`
	Stars   int    `json:"stars"`
	Note    string `json:"note,omitempty"`
	At      string `json:"at"`
}

func (g *Gateway) scRatingsFile() string { return scDataFile(g, "ratings.json") }

func (g *Gateway) scLoadRatings() []scRating {
	var out []scRating
	_ = readJSON(g.scRatingsFile(), &out)
	return out
}

func scRatingSummary(rs []scRating) map[string]any {
	if len(rs) == 0 {
		return map[string]any{"count": 0, "average": 0.0}
	}
	sum := 0
	byStars := map[int]int{}
	for _, r := range rs {
		sum += r.Stars
		byStars[r.Stars]++
	}
	avg := float64(sum*10/len(rs)) / 10
	return map[string]any{"count": len(rs), "average": avg, "by_stars": byStars}
}

func (g *Gateway) registerRatings(mux *http.ServeMux) {
	g.regAPI(mux, "/api/ratings", func(w http.ResponseWriter, r *http.Request) {
		rs := g.scLoadRatings()
		recent := rs
		if len(recent) > 10 {
			recent = recent[len(recent)-10:]
		}
		if recent == nil {
			recent = []scRating{}
		}
		jsonOut(w, map[string]any{"ok": true, "summary": scRatingSummary(rs), "recent": recent})
	})
	g.regAPI(mux, "/api/ratings/add", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Project string `json:"project"`
			Item    int    `json:"item"`
			Stars   int    `json:"stars"`
			Note    string `json:"note"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		if in.Stars < 1 || in.Stars > 5 {
			writeErr(w, 400, "التقييم من 1 لـ 5")
			return
		}
		if in.Project != "" && !g.okProject(w, in.Project) {
			return
		}
		note := strings.TrimSpace(in.Note)
		if len(note) > 500 {
			note = note[:500]
		}
		rs := append(g.scLoadRatings(), scRating{Project: in.Project, Item: in.Item, Stars: in.Stars, Note: note, At: time.Now().Format("2006-01-02 15:04")})
		if len(rs) > 500 {
			rs = rs[len(rs)-500:]
		}
		if err := writeJSON(g.scRatingsFile(), rs); err != nil {
			writeErr(w, 500, "مقدرتش أحفظ")
			return
		}
		jsonOut(w, map[string]any{"ok": true, "summary": scRatingSummary(rs)})
	})
}
