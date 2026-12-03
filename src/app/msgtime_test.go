package app

import (
	"testing"
	"time"
)

func TestStreamD_MsgTime(t *testing.T) {
	now := time.Date(2026, 5, 10, 15, 0, 0, 0, time.UTC)
	ts := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }
	rel := sdMsgTimeCfg{Show: true, Mode: "relative"}
	clk := sdMsgTimeCfg{Show: true, Mode: "clock"}
	cases := []struct {
		ts   string
		c    sdMsgTimeCfg
		want string
	}{
		{ts(10 * time.Second), rel, "دلوقتي"},
		{ts(5 * time.Minute), rel, "من 5 دقيقة"},
		{ts(3 * time.Hour), rel, "من 3 ساعة"},
		{ts(50 * time.Hour), rel, "من 2 يوم"},
		{ts(time.Hour), clk, "14:00"},
		{ts(30 * time.Hour), clk, "2026-05-09 09:00"},
		{ts(time.Hour), sdMsgTimeCfg{Show: false}, ""},
		{"garbage", clk, ""},
	}
	for _, c := range cases {
		if got := sdFormatMsgTime(c.ts, now, c.c); got != c.want {
			t.Errorf("%s %v: got %q want %q", c.ts, c.c, got, c.want)
		}
	}
	g := sdTestGW(t)
	m := sdMux(g)
	if _, o := sdDo(t, m, "GET", "/api/d/msgtime", nil); o["config"].(map[string]any)["show"] != true {
		t.Fatal("default shown")
	}
	sdDo(t, m, "POST", "/api/d/msgtime/set", map[string]any{"show": false, "mode": "relative"})
	c := g.sdMsgTimeLoad()
	if c.Show || c.Mode != "relative" {
		t.Fatalf("%+v", c)
	}
	sdDo(t, m, "POST", "/api/d/msgtime/set", map[string]any{"mode": "weird"})
	if g.sdMsgTimeLoad().Mode != "relative" {
		t.Fatal("invalid mode ignored")
	}
}
