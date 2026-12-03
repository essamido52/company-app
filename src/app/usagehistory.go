package app

// C7: usage history per day and per week, computed from the real request logs
// (data/logs/gateway-YYYY-MM-DD.jsonl). Nothing is invented: a day without a log
// simply does not appear.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type scUsageDay struct {
	Date      string         `json:"date"`
	Requests  int            `json:"requests"`
	Failures  int            `json:"failures"`
	AvgMs     int64          `json:"avg_ms"`
	Providers map[string]int `json:"providers"`
}

// scUsageFromFile reads one day's log file.
func scUsageFromFile(path, date string) (scUsageDay, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return scUsageDay{}, false
	}
	d := scUsageDay{Date: date, Providers: map[string]int{}}
	var totalMs int64
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var e struct {
			Result   string       `json:"result"`
			Ms       int64        `json:"ms"`
			Attempts []attemptLog `json:"attempts"`
		}
		if json.Unmarshal([]byte(ln), &e) != nil {
			continue
		}
		d.Requests++
		totalMs += e.Ms
		if e.Result != "" && e.Result != "ok" {
			d.Failures++
		}
		if len(e.Attempts) > 0 {
			d.Providers[e.Attempts[len(e.Attempts)-1].Provider]++
		}
	}
	if d.Requests == 0 {
		return scUsageDay{}, false
	}
	d.AvgMs = totalMs / int64(d.Requests)
	return d, true
}

// scUsageHistory returns the last n days that actually have a log, newest first.
func scUsageHistory(logDir string, now time.Time, days int) []scUsageDay {
	if days <= 0 || days > 90 {
		days = 14
	}
	var out []scUsageDay
	for i := 0; i < days+7 && len(out) < days; i++ {
		day := now.AddDate(0, 0, -i)
		name := "gateway-" + day.Format("2006-01-02") + ".jsonl"
		if d, ok := scUsageFromFile(filepath.Join(logDir, name), day.Format("2006-01-02")); ok {
			out = append(out, d)
		}
	}
	return out
}

// scISOWeek labels a date as 2026-W49.
func scISOWeek(t time.Time) string {
	y, w := t.ISOWeek()
	return strconv.Itoa(y) + "-W" + pad2(w)
}

func pad2(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

type scUsageWeek struct {
	Week      string         `json:"week"`
	Requests  int            `json:"requests"`
	Failures  int            `json:"failures"`
	AvgMs     int64          `json:"avg_ms"`
	Providers map[string]int `json:"providers"`
	Days      int            `json:"days"`
}

// scUsageByWeek groups day rows into ISO weeks.
func scUsageByWeek(days []scUsageDay) []scUsageWeek {
	byWeek := map[string]*scUsageWeek{}
	var keys []string
	for _, d := range days {
		t, err := time.Parse("2006-01-02", d.Date)
		if err != nil {
			continue
		}
		k := scISOWeek(t)
		w, ok := byWeek[k]
		if !ok {
			w = &scUsageWeek{Week: k, Providers: map[string]int{}}
			byWeek[k] = w
			keys = append(keys, k)
		}
		w.Requests += d.Requests
		w.Failures += d.Failures
		w.AvgMs += int64(d.AvgMs) * int64(d.Requests)
		w.Days++
		for p, n := range d.Providers {
			w.Providers[p] += n
		}
	}
	out := make([]scUsageWeek, 0, len(keys))
	for _, k := range keys {
		w := byWeek[k]
		if w.Requests > 0 {
			w.AvgMs /= int64(w.Requests)
		}
		out = append(out, *w)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Week > out[j].Week })
	return out
}

func (g *Gateway) handleUsageHistory(w http.ResponseWriter, r *http.Request) {
	days := 14
	if v, err := strconv.Atoi(r.URL.Query().Get("days")); err == nil && v > 0 && v <= 90 {
		days = v
	}
	rows := scUsageHistory(g.P.Logs(), g.now(), days)
	weeks := scUsageByWeek(rows)
	var total int
	for _, d := range rows {
		total += d.Requests
	}
	out := map[string]any{"days": rows, "weeks": weeks, "total_requests": total, "source": "data/logs/gateway-*.jsonl"}
	if len(rows) == 0 {
		out["hint"] = "مفيش استخدام متسجل في آخر " + strconv.Itoa(days) + " يوم. أول ما الموديل يشتغل الأرقام هتظهر هنا."
	}
	jsonOut(w, out)
}
