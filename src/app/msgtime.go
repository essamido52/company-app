package app

// D16: timestamps toggle helper for chat messages (show/hide, relative/clock).

import (
	"fmt"
	"net/http"
	"path/filepath"
	"time"
)

type sdMsgTimeCfg struct {
	Show bool   `json:"show"`
	Mode string `json:"mode"` // relative | clock
}

func (g *Gateway) sdMsgTimePath() string { return filepath.Join(g.P.Data(), "msgtime.json") }

func (g *Gateway) sdMsgTimeLoad() sdMsgTimeCfg {
	c := sdMsgTimeCfg{Show: true, Mode: "clock"}
	readJSON(g.sdMsgTimePath(), &c)
	if c.Mode != "relative" {
		c.Mode = "clock"
	}
	return c
}

func sdFormatMsgTime(ts string, now time.Time, c sdMsgTimeCfg) string {
	if !c.Show {
		return ""
	}
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return ""
	}
	t = t.In(now.Location())
	if c.Mode == "relative" {
		d := now.Sub(t)
		switch {
		case d < 0 || d < time.Minute:
			return "دلوقتي"
		case d < time.Hour:
			return fmt.Sprintf("من %d دقيقة", int(d.Minutes()))
		case d < 24*time.Hour:
			return fmt.Sprintf("من %d ساعة", int(d.Hours()))
		}
		return fmt.Sprintf("من %d يوم", int(d.Hours()/24))
	}
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return t.Format("15:04")
	}
	return t.Format("2006-01-02 15:04")
}

func (g *Gateway) registerMsgTime(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/msgtime", func(w http.ResponseWriter, r *http.Request) {
		c := g.sdMsgTimeLoad()
		if ts := r.URL.Query().Get("ts"); ts != "" {
			jsonOut(w, map[string]any{"ok": true, "config": c, "text": sdFormatMsgTime(ts, g.now(), c)})
			return
		}
		jsonOut(w, map[string]any{"ok": true, "config": c})
	})
	g.regAPI(mux, "/api/d/msgtime/set", func(w http.ResponseWriter, r *http.Request) {
		if !sdPost(w, r) {
			return
		}
		c := g.sdMsgTimeLoad()
		var in struct {
			Show *bool
			Mode string
		}
		if sdDecode(r, &in) != nil {
			writeErr(w, 400, "الطلب مش JSON سليم")
			return
		}
		if in.Show != nil {
			c.Show = *in.Show
		}
		if in.Mode == "relative" || in.Mode == "clock" {
			c.Mode = in.Mode
		}
		if writeJSON(g.sdMsgTimePath(), c) != nil {
			writeErr(w, 500, "مقدرتش أحفظ")
			return
		}
		jsonOut(w, map[string]any{"ok": true, "config": c})
	})
}
