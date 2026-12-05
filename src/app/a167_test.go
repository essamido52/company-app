package app

// 167: productivity over time. The panel is only worth showing if its numbers are
// the real request logs, day by day, with a true zero on a day that had no work.
// These tests write real log files on three different days and read the series back.

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestProductivitySeriesCountsRealDays(t *testing.T) {
	g := testGW(t)
	day := time.Date(2026, 12, 5, 10, 0, 0, 0, time.Local)
	g.Now = func() time.Time { return day }

	// today: three requests, two fine and one failed, in the 10 o'clock hour
	g.logRequest("auto", nil, 100*time.Millisecond, "ok")
	g.logRequest("auto", nil, 200*time.Millisecond, "ok")
	g.logRequest("auto", nil, 300*time.Millisecond, "failed")
	// yesterday: one request at 09:00
	g.Now = func() time.Time { return day.AddDate(0, 0, -1).Add(-time.Hour) }
	g.logRequest("auto", nil, 500*time.Millisecond, "ok")
	// two days ago: one request at 08:00
	g.Now = func() time.Time { return day.AddDate(0, 0, -2).Add(-2 * time.Hour) }
	g.logRequest("auto", nil, 700*time.Millisecond, "ok")
	g.Now = func() time.Time { return day }

	out := g.productivitySeries(7)
	if len(out.Days) != 7 {
		t.Fatalf("a week is seven rows, got %d", len(out.Days))
	}
	last := out.Days[6]
	if last.Day != "2026-12-05" || last.Requests != 3 || last.OK != 2 || last.Failed != 1 || last.AvgMs != 200 || last.Busiest != "10:00" {
		t.Fatalf("today's row is wrong: %+v", last)
	}
	y := out.Days[5]
	if y.Requests != 1 || y.OK != 1 || y.Failed != 0 || y.AvgMs != 500 {
		t.Fatalf("yesterday's row is wrong: %+v", y)
	}
	before := out.Days[4]
	if before.Requests != 1 || before.AvgMs != 700 {
		t.Fatalf("two days ago is wrong: %+v", before)
	}
	// a day with no requests is a real zero, and the note says so
	quiet := out.Days[0]
	if quiet.Requests != 0 || quiet.AvgMs != 0 || quiet.Busiest != "" {
		t.Fatalf("a quiet day must read zero, got %+v", quiet)
	}
	if out.Total != 5 {
		t.Fatalf("total requests across the window must match the logs, got %d", out.Total)
	}
}

func TestProductivityWindowIsBounded(t *testing.T) {
	g := testGW(t)
	g.Now = func() time.Time { return time.Date(2026, 12, 5, 12, 0, 0, 0, time.Local) }
	if n := len(g.productivitySeries(1).Days); n != 7 {
		t.Fatalf("the smallest window is a week, got %d", n)
	}
	if n := len(g.productivitySeries(500).Days); n != 30 {
		t.Fatalf("the largest window is 30 days, got %d", n)
	}
}

func TestProductivityHandler(t *testing.T) {
	g := testGW(t)
	g.Now = func() time.Time { return time.Date(2026, 12, 5, 12, 0, 0, 0, time.Local) }
	r := localReq("GET", "http://127.0.0.1/api/d/productivity?days=10", nil)
	r.Header.Set("X-Owner-Token", g.ownerToken)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("productivity route failed: %d %s", w.Code, w.Body.String())
	}
	var out prodOut
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Days) != 10 {
		t.Fatalf("days=10 must give ten rows, got %d", len(out.Days))
	}
	if out.Days[len(out.Days)-1].Day != "2026-12-05" {
		t.Fatalf("the last row is today, got %s", out.Days[len(out.Days)-1].Day)
	}
}
