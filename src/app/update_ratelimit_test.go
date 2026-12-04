package app

// The rate-limit lockout: the app checked GitHub once a minute, GitHub allows 60
// unauthenticated requests an hour, so within the hour the app could not check for its own
// update at all, and the panel showed a scary error instead of a pause.

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRateLimitPausesChecks(t *testing.T) {
	var hits int32
	reset := time.Now().Add(20 * time.Minute)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"message":"API rate limit exceeded"}`))
	}))
	defer srv.Close()

	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old := NativeUI
	NativeUI = "1"
	defer func() { NativeUI = old }()

	cfg := UpdateConfig{APIBase: srv.URL, WebBase: srv.URL, Repo: "o/r"}
	g.saveUpdateCfg(cfg)
	info := g.checkUpdateNetNative(cfg, UpdateInfo{Current: "native-win-3"})
	if !info.RateLimited {
		t.Fatalf("a 403 must be reported as a pause, got %+v", info)
	}
	if info.Error != "" {
		t.Fatalf("a rate limit is not a fault to show: %q", info.Error)
	}
	if info.NextCheck == "" || !strings.Contains(info.Message, "الفحص الجاي") {
		t.Fatalf("the panel needs the next check time: %+v", info)
	}

	// the pause is saved, so a restart does not walk straight back into a 403
	if until := g.checksBlockedUntil(); until.IsZero() {
		t.Fatal("the pause was not recorded")
	}
	after := atomic.LoadInt32(&hits)

	// a normal check (and a forced one) while paused must not touch the network at all
	for i := 0; i < 3; i++ {
		got := g.checkUpdate(i == 2)
		if !got.RateLimited {
			t.Fatalf("a check while paused must say so, got %+v", got)
		}
	}
	if n := atomic.LoadInt32(&hits); n != after {
		t.Fatalf("checks while paused made %d more request(s)", n-after)
	}

	// and the loop must wait at least until the pause ends
	if d := g.nextCheckDelay(info); d < 10*time.Minute {
		t.Fatalf("the loop would check again in %v, inside the pause", d)
	}
}

func TestRetryAfterIsHonoured(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := UpdateConfig{APIBase: srv.URL, WebBase: srv.URL, Repo: "o/r"}
	g.saveUpdateCfg(cfg)
	before := time.Now()
	g.checkUpdateNetNative(cfg, UpdateInfo{Current: "native-win-3"})
	until := g.checksBlockedUntil()
	if until.IsZero() {
		t.Fatal("Retry-After was ignored")
	}
	if d := until.Sub(before); d < 100*time.Second || d > 4*time.Minute {
		t.Fatalf("Retry-After 120 gave a pause of %v", d)
	}
}

// A pending update must stay installable while the source is rate limiting us.
func TestKnownUpdateStaysInstallableWhilePaused(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := UpdateConfig{Repo: "o/r", BlockedUntil: time.Now().Add(20 * time.Minute).Format(time.RFC3339)}
	g.saveUpdateCfg(cfg)
	g.mu.Lock()
	g.lastUpdate = UpdateInfo{Available: true, Latest: "native-win-9", zipURL: "http://x/z.zip", sumURL: "http://x/z.sha256", CheckedAt: "23:50"}
	g.lastCheckAt = time.Now().Add(-time.Hour)
	g.mu.Unlock()
	info := g.checkUpdate(true)
	if !info.Available || info.Latest != "native-win-9" || info.zipURL == "" {
		t.Fatalf("a known update must stay installable: %+v", info)
	}
	if !info.RateLimited || !strings.Contains(info.Message, "جاهزة للتثبيت") {
		t.Fatalf("the panel must say it is a pause and the update is still ready: %+v", info)
	}
}

// An empty or all-404 candidate list is "unknown", never "you are current".
func TestAtomEmptyIsUnknownNotNoRelease(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	oldV := Version
	Version = "native-win-3"
	defer func() { Version = oldV }()
	_, err = g.fetchReleasesAtom(UpdateConfig{APIBase: srv.URL, WebBase: srv.URL, Repo: "o/r"})
	if err == nil || !strings.Contains(err.Error(), "مفيش معلومات مؤكدة") {
		t.Fatalf("all-404 must be unknown, got %v", err)
	}
}

// The normal path must be free: a conditional request (ETag) costs no quota.
func TestETagMakesTheCheckFree(t *testing.T) {
	var full, cond int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"abc"` {
			atomic.AddInt32(&cond, 1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		atomic.AddInt32(&full, 1)
		w.Header().Set("ETag", `"abc"`)
		w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := UpdateConfig{APIBase: srv.URL, WebBase: srv.URL, Repo: "o/r"}
	g.saveUpdateCfg(cfg)
	g.checkUpdateNetNative(cfg, UpdateInfo{Current: "native-win-3"})
	cfg = g.loadUpdateCfg()
	if cfg.ETagNative == "" {
		t.Fatal("the ETag was not stored")
	}
	// the source is pinned in a real build, so a test points it back at its own server
	cfg.APIBase, cfg.WebBase = srv.URL, srv.URL
	g.checkUpdateNetNative(cfg, UpdateInfo{Current: "native-win-3"})
	if atomic.LoadInt32(&cond) != 1 {
		t.Fatalf("the second check was not conditional (full=%d cond=%d)", full, cond)
	}
}
