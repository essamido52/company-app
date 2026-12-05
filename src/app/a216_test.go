package app

// 216: the marketing numbers. Views were already counted; what was missing is visits
// (distinct readers, not page loads), downloads, and the point where a reader stops
// on a page. These tests drive the real beacon the served page calls, then read the
// numbers back through the real stats route.

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mktProject(t *testing.T, g *Gateway, name string) {
	t.Helper()
	root := filepath.Join(g.P.Root, "projects", name)
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	page := `<!doctype html><html lang="ar"><head><meta charset="utf-8"><title>صفحة</title></head><body><h1>أهلا</h1></body></html>`
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "report.pdf"), []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func beacon(g *Gateway, project, path string, pct int, visitor string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]any{"project": project, "path": path, "pct": pct, "visitor": visitor})
	r := localReq("POST", "http://127.0.0.1/api/mkt/beacon", strings.NewReader(string(b)))
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	return w
}

func TestBeaconCountsVisitsAndStopPoint(t *testing.T) {
	g := testGW(t)
	mem := openTestStore(t, g.P.Data())
	g.Mem = mem
	defer mem.Close()
	mktProject(t, g, "shop")

	if w := beacon(g, "shop", "/preview/shop/", 40, "v-one"); w.Code != 200 {
		t.Fatalf("beacon failed: %d %s", w.Code, w.Body.String())
	}
	beacon(g, "shop", "/preview/shop/", 80, "v-two")
	beacon(g, "shop", "/preview/shop/", 60, "v-one") // the same reader again is still one visit

	if n := mem.Visits("shop"); n != 2 {
		t.Fatalf("two distinct readers must count as two visits, got %d", n)
	}
	ss := mem.ScrollStats("shop")
	if len(ss) != 1 || ss[0].Samples != 3 || ss[0].MaxPct != 80 || ss[0].AvgPct != 60 {
		t.Fatalf("the stop points must be the real ones (3 samples, max 80, avg 60), got %+v", ss)
	}
}

func TestBeaconRefusesJunk(t *testing.T) {
	g := testGW(t)
	mem := openTestStore(t, g.P.Data())
	g.Mem = mem
	defer mem.Close()
	if w := beacon(g, "../config", "/x", 10, "v"); w.Code != 400 {
		t.Fatalf("a bad project name must be refused, got %d", w.Code)
	}
	r := localReq("GET", "http://127.0.0.1/api/mkt/beacon", nil)
	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, r)
	if rec.Code != 405 {
		t.Fatalf("the beacon is a POST, got %d", rec.Code)
	}
}

func TestMarketingStatsShowVisitsDownloadsAndScroll(t *testing.T) {
	g := testGW(t)
	mem := openTestStore(t, g.P.Data())
	g.Mem = mem
	defer mem.Close()
	mktProject(t, g, "shop")
	beacon(g, "shop", "/preview/shop/", 100, "v-one")
	mem.LogView("shop", "report.pdf", "file") // a download is a served non-page file

	qr := localReq("GET", "http://127.0.0.1/api/marketing/stats?project=shop", nil)
	qr.Header.Set("X-Owner-Token", g.ownerToken)
	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, qr)
	if rec.Code != 200 {
		t.Fatalf("stats failed: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Visits    int          `json:"visits"`
		Downloads int          `json:"downloads"`
		Scroll    []scrollStat `json:"scroll"`
		Pages     []viewStat   `json:"pages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Visits != 1 || out.Downloads < 1 || len(out.Scroll) != 1 || out.Scroll[0].MaxPct != 100 {
		t.Fatalf("stats must carry visits, downloads and the stop point: %+v", out)
	}
}

// The served page must carry the beacon, with its own project baked in, or the
// numbers above would never arrive from a real reader.
func TestServedPageCarriesTheBeacon(t *testing.T) {
	g := testGW(t)
	mem := openTestStore(t, g.P.Data())
	g.Mem = mem
	defer mem.Close()
	mktProject(t, g, "shop")
	r := localReq("GET", "http://127.0.0.1/preview/shop/", nil)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("preview failed: %d", w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{"/api/mkt/beacon", "zx_v", `"shop"`, "pagehide"} {
		if !strings.Contains(body, want) {
			t.Fatalf("the served page is missing %q, so visits and stop points cannot be measured", want)
		}
	}
}
