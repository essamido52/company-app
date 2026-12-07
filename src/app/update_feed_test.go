package app

// The frequent check must cost no API quota: poll the releases atom feed (a static page),
// and only ask the API about a tag the feed shows and this build does not know. The API
// fallback keeps its 15-minute floor, and the panel says which path is running.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// atomFeed builds a feed listing the given tags, newest last, like GitHub's.
func atomFeed(tags ...string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><feed xmlns="http://www.w3.org/2005/Atom">`)
	for _, t := range tags {
		fmt.Fprintf(&b, `<entry><id>tag:github.com,2008:Repository/1/%s</id><link rel="alternate" type="text/html" href="https://github.com/o/r/releases/tag/%s"/></entry>`, t, t)
	}
	b.WriteString(`</feed>`)
	return b.String()
}

// feedServer answers the atom feed and the API, counting the API requests separately: the
// whole point is that the frequent path spends no API calls.
type feedServer struct {
	srv      *httptest.Server
	apiHits  int32
	feedHits int32
}

func newFeedServer(t *testing.T, feed func() (int, string), api func(w http.ResponseWriter, r *http.Request)) *feedServer {
	t.Helper()
	fs := &feedServer{}
	fs.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/releases.atom") {
			atomic.AddInt32(&fs.feedHits, 1)
			code, body := feed()
			w.WriteHeader(code)
			w.Write([]byte(body))
			return
		}
		if strings.Contains(r.URL.Path, "/releases") {
			atomic.AddInt32(&fs.apiHits, 1)
			if api != nil {
				api(w, r)
				return
			}
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(404) // download URLs and everything else: not there
	}))
	t.Cleanup(fs.srv.Close)
	return fs
}

func (fs *feedServer) cfg() UpdateConfig {
	return UpdateConfig{APIBase: fs.srv.URL, WebBase: fs.srv.URL, Repo: "o/r"}
}

func setVersion(t *testing.T, v string) {
	t.Helper()
	old := Version
	Version = v
	t.Cleanup(func() { Version = old })
}

// The feed already lists what is running: no API request at all, and the loop runs at the
// owner's chosen cadence, not the API's 15 minutes.
func TestFeedModeChecksWithoutTheAPI(t *testing.T) {
	nativeUI(t)
	setVersion(t, "native-win-43")
	fs := newFeedServer(t, func() (int, string) { return 200, atomFeed("native-win-42", "native-win-43") }, nil)
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	info := g.checkUpdateNetNative(fs.cfg(), UpdateInfo{Current: Version})
	if n := atomic.LoadInt32(&fs.apiHits); n != 0 {
		t.Fatalf("a check that finds nothing new made %d API request(s)", n)
	}
	if info.CheckMode != "feed" {
		t.Fatalf("the panel must know the free path is running, got %q", info.CheckMode)
	}
	if info.Available {
		t.Fatal("nothing newer than the running build is on the feed")
	}
	d := g.nextCheckDelay(info)
	// الفاصل بقى اللي المستخدم اختاره (الافتراضي ٦٠)، فالاختبار يقيسه من الإعداد
	// نفسه مش من رقم مدفون: أي تغيير في الافتراضي مش المفروض يكسر الفحص
	every := g.loadUpdateCfg().everyMinutes()
	if d < time.Duration(every)*time.Minute || d > time.Duration(every)*time.Minute+updateFeedJitter {
		t.Fatalf("the feed path must run at %d minutes plus jitter, got %v", every, d)
	}
}

// The feed is down: fall back to the API, and the floor stays 15 minutes even when the owner
// asked for 5, because the API is what has a quota.
func TestFeedDownFallsBackToAPIWithTheOldFloor(t *testing.T) {
	nativeUI(t)
	setVersion(t, "native-win-43")
	fs := newFeedServer(t, func() (int, string) { return 500, "boom" }, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[]`))
	})
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := fs.cfg()
	cfg.CheckEveryMinutes = 5
	g.saveUpdateCfg(cfg)
	info := g.checkUpdateNetNative(cfg, UpdateInfo{Current: Version})
	if info.CheckMode != "api" {
		t.Fatalf("a dead feed must report the API path, got %q", info.CheckMode)
	}
	if n := atomic.LoadInt32(&fs.apiHits); n == 0 {
		t.Fatal("the API must be used when the feed is down")
	}
	if d := g.nextCheckDelay(info); d < updateCheckFloor {
		t.Fatalf("the API path must keep the 15-minute floor, got %v", d)
	}
}

// An old tag in the feed (a stale cache, an old release) must not trigger an API call.
func TestFeedStaleDoesNotSpendQuota(t *testing.T) {
	nativeUI(t)
	setVersion(t, "native-win-43")
	fs := newFeedServer(t, func() (int, string) { return 200, atomFeed("native-win-9", "native-win-40") }, nil)
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	info := g.checkUpdateNetNative(fs.cfg(), UpdateInfo{Current: Version})
	if n := atomic.LoadInt32(&fs.apiHits); n != 0 {
		t.Fatalf("a stale feed made %d API request(s)", n)
	}
	if info.Available || info.Latest != "" {
		t.Fatalf("an older tag must not be offered: %+v", info)
	}
}

// A tag the build does not know: ask the API once, get the asset details, and do not ask
// again while the same tag stays on the feed.
func TestFeedNewTagAsksTheAPIOnce(t *testing.T) {
	nativeUI(t)
	setVersion(t, "native-win-43")
	asset := assetNames()[0]
	fs := newFeedServer(t, func() (int, string) { return 200, atomFeed("native-win-43", "native-win-44") }, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/releases/tags/native-win-44") {
			w.WriteHeader(404)
			return
		}
		json.NewEncoder(w).Encode(ghRelease{Tag: "native-win-44", Assets: []ghAsset{
			{Name: asset, URL: "http://x/z.zip"},
			{Name: asset + ".sha256", URL: "http://x/z.zip.sha256"},
		}})
	})
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g.updateSrcOverride = true // tests run their own update server
	cfg := fs.cfg()
	g.saveUpdateCfg(cfg)
	info := g.checkUpdate(true)
	if !info.Available || info.Latest != "native-win-44" {
		t.Fatalf("a new tag on the feed must become an available update: %+v", info)
	}
	if info.zipURL == "" || info.sumURL == "" {
		t.Fatalf("the asset details must come from the API: %+v", info)
	}
	if info.CheckMode != "feed" {
		t.Fatalf("the frequent path is still the feed, got %q", info.CheckMode)
	}
	if n := atomic.LoadInt32(&fs.apiHits); n != 1 {
		t.Fatalf("one new tag must cost exactly one API request, got %d", n)
	}
	// the same tag a moment later: the answer is reused, no second API request
	g.checkUpdate(true)
	if n := atomic.LoadInt32(&fs.apiHits); n != 1 {
		t.Fatalf("the same tag was asked again: %d API requests", n)
	}
}

// The feed shows a tag the API does not know yet (the workflow is still uploading): say that
// plainly, do not claim the owner is current, and look again next time.
func TestFeedTagTheAPIDoesNotKnowYet(t *testing.T) {
	nativeUI(t)
	setVersion(t, "native-win-43")
	fs := newFeedServer(t, func() (int, string) { return 200, atomFeed("native-win-44") }, nil) // API 404s everything
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	info := g.checkUpdateNetNative(fs.cfg(), UpdateInfo{Current: Version})
	if info.Available {
		t.Fatal("a release we cannot describe yet must not be offered as installable")
	}
	if info.Latest != "native-win-44" {
		t.Fatalf("the tag the feed shows must be reported: %+v", info)
	}
	if info.Error != "" {
		t.Fatalf("this is not a fault to show as an error: %q", info.Error)
	}
	if !strings.Contains(info.Message, "بنحضر تفاصيلها") {
		t.Fatalf("the panel must say the details are still coming: %q", info.Message)
	}
}

// Quota locked: the API pause is honoured exactly as before (no requests at all), and an
// update we already know about stays installable.
func TestQuotaLockedWithHealthyFeed(t *testing.T) {
	nativeUI(t)
	setVersion(t, "native-win-43")
	fs := newFeedServer(t, func() (int, string) { return 200, atomFeed("native-win-44") }, nil)
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g.updateSrcOverride = true
	cfg := fs.cfg()
	cfg.BlockedUntil = time.Now().Add(20 * time.Minute).Format(time.RFC3339)
	g.saveUpdateCfg(cfg)
	g.mu.Lock()
	g.lastUpdate = UpdateInfo{Current: Version, Latest: "native-win-44", Available: true, zipURL: "u", sumURL: "s"}
	g.mu.Unlock()
	info := g.checkUpdate(true)
	if n := atomic.LoadInt32(&fs.apiHits); n != 0 {
		t.Fatalf("a paused API got %d request(s)", n)
	}
	if n := atomic.LoadInt32(&fs.feedHits); n != 0 {
		t.Fatalf("a pause must not start new checks: %d feed request(s)", n)
	}
	if !info.RateLimited || info.NextCheck == "" {
		t.Fatalf("a pause must say when the next check is: %+v", info)
	}
	if !info.Available {
		t.Fatal("a known update must stay installable while the API is paused")
	}
}

// The owner's choice is saved, validated, and it sets the feed cadence only.
func TestCheckEveryChoiceIsHonouredAndSaved(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(g.Handler())
	defer srv.Close()
	post := func(body string) (int, string) {
		resp, err := srv.Client().Post(srv.URL+"/api/update/interval", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b strings.Builder
		buf := make([]byte, 4096)
		for {
			n, err := resp.Body.Read(buf)
			b.Write(buf[:n])
			if err != nil {
				break
			}
		}
		return resp.StatusCode, b.String()
	}
	if code, body := post(`{"minutes":30}`); code != 200 {
		t.Fatalf("a valid choice was refused: %d %s", code, body)
	}
	if got := g.loadUpdateCfg().everyMinutes(); got != 30 {
		t.Fatalf("the choice was not saved, got %d", got)
	}
	if code, _ := post(`{"minutes":7}`); code != 400 {
		t.Fatalf("an interval nobody offers must be refused, got %d", code)
	}
	if got := g.loadUpdateCfg().everyMinutes(); got != 30 {
		t.Fatal("a refused choice must not change the saved one")
	}
	// the delay follows the choice on the feed path and never below 15 on the API path
	feedInfo := UpdateInfo{CheckMode: "feed"}
	if d := g.nextCheckDelay(feedInfo); d < 30*time.Minute {
		t.Fatalf("the feed path must wait the chosen 30 minutes, got %v", d)
	}
	apiInfo := UpdateInfo{CheckMode: "api"}
	if d := g.nextCheckDelay(apiInfo); d < updateCheckFloor {
		t.Fatalf("the API path must keep its 15-minute floor, got %v", d)
	}
}
