package app

import (
	"strings"
	"testing"
	"time"
)

func TestStreamCTrayToggle(t *testing.T) {
	g := testGW(t)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	g.Now = func() time.Time { return now }
	st, err := scTraySet(g, true, now)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Enabled || st.Since.IsZero() {
		t.Fatalf("state = %+v", st)
	}
	// where there is no real tray the state line must not claim background mode
	want := "شغال في الخلفية"
	if !traySupported {
		want = "مش متاح"
	}
	if !strings.Contains(scTrayDescribe(st, now.Add(90*time.Minute)), want) {
		t.Fatalf("describe = %q", scTrayDescribe(st, now))
	}
	code, out := scGet(t, g, "/api/tray")
	if code != 200 || out["enabled"] != true {
		t.Fatalf("get: %d %v", code, out)
	}
	code, out = scPost(t, g, "/api/tray", map[string]any{"enabled": false})
	if code != 200 || out["enabled"] != false {
		t.Fatalf("off: %d %v", code, out)
	}
}

func TestStreamCHumanAgo(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{30 * time.Second, "أقل من دقيقة"},
		{time.Minute, "دقيقة"},
		{2 * time.Minute, "دقيقتين"},
		{5 * time.Minute, "5 دقايق"},
		{time.Hour, "ساعة"},
		{3 * time.Hour, "3 ساعة"},
	}
	for _, c := range cases {
		if got := scHumanAgo(c.d); got != c.want {
			t.Fatalf("%s -> %q, want %q", c.d, got, c.want)
		}
	}
}
