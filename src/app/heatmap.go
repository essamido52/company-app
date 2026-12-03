package app

// C24: provider health over the last 24 hours as a heatmap, built from the real
// request logs. Each cell is one hour: how many requests worked and how many failed.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type scHeatCell struct {
	Hour  int    `json:"hour"`
	OK    int    `json:"ok"`
	Fail  int    `json:"fail"`
	Level int    `json:"level"` // 0 = no data, 1 = all failed, 4 = all fine
	Label string `json:"label,omitempty"`
}

type scHeatRow struct {
	Provider string       `json:"provider"`
	Cells    []scHeatCell `json:"cells"`
	Total    int          `json:"total"`
	Failures int          `json:"failures"`
}

// scHeatLevel maps a cell to 0..4: 0 no traffic, 4 healthy, 1 mostly failing.
func scHeatLevel(ok, fail int) int {
	if ok+fail == 0 {
		return 0
	}
	if fail == 0 {
		return 4
	}
	ratio := float64(fail) / float64(ok+fail)
	switch {
	case ratio <= 0.1:
		return 3
	case ratio <= 0.3:
		return 2
	default:
		return 1
	}
}

// scHeatmap reads today's and yesterday's logs and buckets the last 24 hours.
func scHeatmap(logDir string, now time.Time) []scHeatRow {
	type acc struct {
		ok, fail [24]int
	}
	byProv := map[string]*acc{}
	start := now.Add(-24 * time.Hour)
	for _, day := range []time.Time{start, now} {
		path := filepath.Join(logDir, "gateway-"+day.Format("2006-01-02")+".jsonl")
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, ln := range strings.Split(string(b), "\n") {
			if strings.TrimSpace(ln) == "" {
				continue
			}
			var e struct {
				Time     string       `json:"time"`
				Result   string       `json:"result"`
				Attempts []attemptLog `json:"attempts"`
			}
			if json.Unmarshal([]byte(ln), &e) != nil || len(e.Attempts) == 0 {
				continue
			}
			t, err := time.Parse(time.RFC3339, e.Time)
			if err != nil || t.Before(start) || t.After(now) {
				continue
			}
			prov := e.Attempts[len(e.Attempts)-1].Provider
			a := byProv[prov]
			if a == nil {
				a = &acc{}
				byProv[prov] = a
			}
			hour := (t.Hour() - now.Hour() + 24) % 24 // 0 = oldest hour, 23 = the current hour
			if e.Result != "" && e.Result != "ok" {
				a.fail[hour]++
			} else {
				a.ok[hour]++
			}
		}
	}
	var rows []scHeatRow
	for prov, a := range byProv {
		r := scHeatRow{Provider: prov, Cells: make([]scHeatCell, 24)}
		for h := 0; h < 24; h++ {
			cell := scHeatCell{Hour: h, OK: a.ok[h], Fail: a.fail[h]}
			cell.Level = scHeatLevel(cell.OK, cell.Fail)
			at := start.Add(time.Duration(h+1) * time.Hour)
			cell.Label = at.Format("15:04")
			r.Cells[h] = cell
			r.Total += cell.OK + cell.Fail
			r.Failures += cell.Fail
		}
		rows = append(rows, r)
	}
	for i := 0; i < len(rows); i++ {
		for j := i + 1; j < len(rows); j++ {
			if rows[j].Total > rows[i].Total {
				rows[i], rows[j] = rows[j], rows[i]
			}
		}
	}
	return rows
}

func (g *Gateway) handleHealthHeatmap(w http.ResponseWriter, r *http.Request) {
	rows := scHeatmap(g.P.Logs(), g.now())
	out := map[string]any{"window_hours": 24, "providers": rows, "count": len(rows), "source": "data/logs/gateway-*.jsonl"}
	if len(rows) == 0 {
		out["hint"] = "مفيش استخدام متسجل في آخر 24 ساعة، فالخريطة فاضية."
	}
	jsonOut(w, out)
}
