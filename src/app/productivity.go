package app

// 167: productivity over time. The heatmap shows success and failure per hour of
// the day; this shows the days themselves: how much real work went through the
// app each day, how much of it worked, and how long a request took. Every number
// comes from the request logs, and a day with no requests is a real zero, not a
// gap filled with an estimate.

import (
	"net/http"
	"strconv"
	"time"
)

type prodDay struct {
	Day      string `json:"day"`
	Requests int    `json:"requests"`
	OK       int    `json:"ok"`
	Failed   int    `json:"failed"`
	AvgMs    int64  `json:"avg_ms"`
	Busiest  string `json:"busiest_hour,omitempty"` // the hour with the most requests
}

type prodOut struct {
	Days  []prodDay `json:"days"`
	Note  string    `json:"note"`
	Total int       `json:"total_requests"`
}

func (g *Gateway) productivitySeries(days int) prodOut {
	if days < 7 {
		days = 7
	}
	if days > 30 {
		days = 30
	}
	entries := g.readRecentLogs(days)
	type acc struct {
		ok, failed int
		ms         int64
		hours      map[int]int
	}
	by := map[string]*acc{}
	for _, e := range entries {
		ts, err := time.Parse(time.RFC3339, e.Time)
		if err != nil {
			continue
		}
		key := ts.Format("2006-01-02")
		a := by[key]
		if a == nil {
			a = &acc{hours: map[int]int{}}
			by[key] = a
		}
		if e.Result == "ok" {
			a.ok++
		} else {
			a.failed++
		}
		a.ms += e.Ms
		a.hours[ts.Hour()]++
	}
	now := g.now()
	out := prodOut{Note: "الأرقام دي من لوجات الطلبات الحقيقية. اليوم اللي مفيش فيه طلبات بيظهر صفر، مش تقدير.", Total: len(entries)}
	for i := days - 1; i >= 0; i-- {
		key := now.AddDate(0, 0, -i).Format("2006-01-02")
		d := prodDay{Day: key}
		if a := by[key]; a != nil {
			d.Requests = a.ok + a.failed
			d.OK = a.ok
			d.Failed = a.failed
			if d.Requests > 0 {
				d.AvgMs = a.ms / int64(d.Requests)
			}
			best, bh := -1, 0
			for h, n := range a.hours {
				if n > best || (n == best && h < bh) {
					best, bh = n, h
				}
			}
			d.Busiest = strconv.Itoa(bh) + ":00"
		}
		out.Days = append(out.Days, d)
	}
	return out
}

func (g *Gateway) handleProductivity(w http.ResponseWriter, r *http.Request) {
	days := 14
	if v := r.URL.Query().Get("days"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			days = n
		}
	}
	jsonOut(w, g.productivitySeries(days))
}
