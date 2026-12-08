package app

// Pollinations (keyless, anonymous): every documented limit is enforced locally.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type pollClock struct {
	mu sync.Mutex
	t  time.Time
	sl []time.Duration
}

func (c *pollClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }

func pollSetup(t *testing.T, h http.HandlerFunc) (*Gateway, *pollClock, *int32) {
	t.Helper()
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	g := testGW(t)
	clk := &pollClock{t: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)}
	g.Now = clk.now
	oldSleep := pollSleep
	pollSleep = func(ctx context.Context, d time.Duration) error {
		clk.mu.Lock()
		clk.sl = append(clk.sl, d)
		clk.t = clk.t.Add(d)
		clk.mu.Unlock()
		return nil
	}
	t.Cleanup(func() { pollSleep = oldSleep })
	p := pollinationsDefault()
	p.BaseURL, p.Enabled = srv.URL, true
	setup(g, []Provider{p}, nil, map[string][]string{pollProviderID: {pollModel}})
	return g, clk, &hits
}

func okPoll(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"seen": r.Header.Get("Authorization") + "|" + r.URL.Path, "choices": []any{map[string]any{"message": map[string]string{"content": "hi"}}}})
}

func TestPollinationsShipsOnLightAndKeyless(t *testing.T) {
	var found bool
	for _, p := range defaultProviders() {
		if p.ID == pollProviderID {
			found = true
			if !p.Enabled {
				t.Fatal("the owner decided it ships ON (Dec 4 6:30 PM); it is kept off strong work by its tier, not by the switch")
			}
			if len(p.StaticModels) != 1 || p.StaticModels[0] != pollModel {
				t.Fatalf("one documented model: %v", p.StaticModels)
			}
		}
	}
	if !found {
		t.Fatal("provider missing")
	}
	g, _, hits := pollSetup(t, okPoll)
	if g.tierOf(pollModel) != 9 {
		t.Fatal("a light model, never strong work")
	}
	// z126: من غير أي مفتاح، البناء كمان بيمشي على الموديل المجاني (قرار المالك).
	// القاعدة القديمة باقية لكل واحد عنده مفتاح.
	if g.hasAnyKey() && (len(g.candidates("auto-build")) != 0 || len(g.candidates("auto-strong")) != 0) {
		t.Fatal("مع وجود مفتاح: الموديل المجاني مايتاخدش للبناء ولا للعمل القوي")
	}
	// z125: من غير أي مفتاح، الشات العادي هو اللي بيشتغل على الموديل المجاني
	if !g.hasAnyKey() && len(g.candidates("auto")) == 0 {
		t.Fatal("z125: الشات العادي فاضي من غير مفتاح")
	}
	w := post(g, pollProviderID+"|"+pollModel, false)
	if w.Code != 200 || *hits != 1 {
		t.Fatalf("explicit pick works: %d hits=%d %s", w.Code, *hits, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"seen":"|/openai"`) {
		t.Fatalf("no key is sent, endpoint is /openai: %q", w.Body.String())
	}
}

func TestPollinationsWaitsForTheGapInsteadOfFailing(t *testing.T) {
	g, clk, hits := pollSetup(t, okPoll)
	for i := 0; i < 3; i++ {
		if w := post(g, pollProviderID+"|"+pollModel, false); w.Code != 200 {
			t.Fatalf("call %d must queue, not fail: %d", i, w.Code)
		}
	}
	if *hits != 3 || len(clk.sl) != 2 {
		t.Fatalf("hits=%d sleeps=%v", *hits, clk.sl)
	}
	for _, d := range clk.sl {
		if d < 45*time.Second || d > 47*time.Second {
			t.Fatalf("gap must be at least the documented 45s: %v", d)
		}
	}
}

func TestPollinationsDailyCapIsOwnCounterAndResetsAtUTCMidnight(t *testing.T) {
	g, clk, hits := pollSetup(t, okPoll)
	g.poll.loaded, g.poll.day, g.poll.used = true, "2026-12-04", pollDailyCap-1
	if w := post(g, pollProviderID+"|"+pollModel, false); w.Code != 200 {
		t.Fatalf("the 100th is allowed: %d", w.Code)
	}
	w := post(g, pollProviderID+"|"+pollModel, false)
	if w.Code == 200 || *hits != 1 {
		t.Fatalf("the 101st never leaves the machine: %d hits=%d", w.Code, *hits)
	}
	st := g.pollStatus()
	if st["used"].(int) != 100 || st["remaining"].(int) != 0 {
		t.Fatalf("status: %v", st)
	}
	found := false
	for _, it := range g.mhItems() {
		if it.Provider == pollProviderID && it.Fails > 0 && strings.Contains(it.Detail, "100") {
			found = true
		}
	}
	if !found {
		t.Fatal("the exhaustion is written to the model health record")
	}
	clk.mu.Lock()
	clk.t = time.Date(2026, 12, 5, 0, 0, 5, 0, time.UTC)
	clk.mu.Unlock()
	if w := post(g, pollProviderID+"|"+pollModel, false); w.Code != 200 {
		t.Fatalf("a new UTC day, a new 100: %d", w.Code)
	}
	if g.pollStatus()["used"].(int) != 1 {
		t.Fatal("the counter restarted")
	}
}

func TestPollinationsCounterSurvivesARestart(t *testing.T) {
	g, _, _ := pollSetup(t, okPoll)
	post(g, pollProviderID+"|"+pollModel, false)
	post(g, pollProviderID+"|"+pollModel, false)
	g.poll = pollState{}
	if g.pollStatus()["used"].(int) != 2 {
		t.Fatalf("saved to data/pollinations.json: %v", g.pollStatus())
	}
}

func TestPollinations402MeansWaitNotPaidNotGone(t *testing.T) {
	g, _, hits := pollSetup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "90")
		w.WriteHeader(402)
		w.Write([]byte("limit"))
	})
	w := post(g, pollProviderID+"|"+pollModel, false)
	if g.paidBlocked[pollProviderID+"/"+pollModel] {
		t.Fatal("402 here is the free limit, the model is not blocked as paid")
	}
	// z129: 402 بيتعاد زي 429 و503 (زي ما الكومنت بيقول)، وبعدها رسالة حد واضحة
	if *hits != 3 {
		t.Fatalf("عدد محاولات 402 لازم 3، طلع %d", *hits)
	}
	if !strings.Contains(w.Body.String(), "استنى") && !strings.Contains(w.Body.String(), "الحد") && !strings.Contains(w.Body.String(), "limit") {
		t.Fatalf("لازم رسالة حد واضحة للمستخدم: %s", w.Body.String())
	}
	if g.acc[pollAnonAccount] != nil && g.acc[pollAnonAccount].Invalid {
		t.Fatal("never marked invalid")
	}
}

func TestPollinationsTooLongPromptIsNotSent(t *testing.T) {
	g, _, hits := pollSetup(t, okPoll)
	b, _ := json.Marshal(map[string]any{"model": pollProviderID + "|" + pollModel, "messages": []any{map[string]string{"role": "user", "content": strings.Repeat("ا", pollMaxPromptLen+1)}}})
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, localReq("POST", "http://127.0.0.1/v1/chat/completions", bytes.NewReader(b)))
	if *hits != 0 || w.Code == 200 {
		t.Fatalf("over 16000 chars is refused locally: hits=%d code=%d", *hits, w.Code)
	}
	if g.pollStatus()["used"].(int) != 0 {
		t.Fatal("and costs no daily reply")
	}
}

func TestPollinationsOneAtATime(t *testing.T) {
	old := pollMinGap
	pollMinGap = 0
	t.Cleanup(func() { pollMinGap = old })
	var cur, max int32
	g, _, _ := pollSetup(t, func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&cur, 1)
		for {
			m := atomic.LoadInt32(&max)
			if n <= m || atomic.CompareAndSwapInt32(&max, m, n) {
				break
			}
		}
		time.Sleep(60 * time.Millisecond)
		atomic.AddInt32(&cur, -1)
		okPoll(w, r)
	})
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); post(g, pollProviderID+"|"+pollModel, false) }()
	}
	wg.Wait()
	if max != 1 {
		t.Fatalf("documented: one at a time, saw %d at once", max)
	}
}

func TestPollinationsIsNeverProbedAndHasAStatusRoute(t *testing.T) {
	g, _, hits := pollSetup(t, okPoll)
	ps := &probeState{}
	g.ProbeAll(ps)
	if *hits != 0 {
		t.Fatal("a probe would spend one of the 100 daily replies")
	}
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, localReq("GET", "http://127.0.0.1/api/pollinations", nil))
	var o map[string]any
	if json.Unmarshal(w.Body.Bytes(), &o) != nil || o["cap"].(float64) != 100 || o["min_gap_sec"].(float64) != 45 {
		t.Fatalf("status: %s", w.Body.String())
	}
}

func TestPollinationsCardWiring(t *testing.T) {
	uiWant(t, uiIndex(t), "pollShow()", "/api/pollinations", "Pollinations")
}

// Only the router may use the keyless provider: bench, probe, A/B and the playground enumerate
// usableAccounts and must never find an account for it (that would spend its daily replies).
func TestPollinationsIsInvisibleToEveryAutomaticEnumerator(t *testing.T) {
	g, _, hits := pollSetup(t, okPoll)
	if len(g.usableAccounts(g.Providers[0])) != 0 {
		t.Fatal("no account outside the router")
	}
	if len(g.routerAccounts(g.Providers[0])) != 1 {
		t.Fatal("the router has the anonymous account")
	}
	if *hits != 0 {
		t.Fatal("nothing was sent")
	}
}

type recordRT struct {
	mu    sync.Mutex
	hosts []string
}

func (r *recordRT) RoundTrip(q *http.Request) (*http.Response, error) {
	r.mu.Lock()
	r.hosts = append(r.hosts, q.URL.Host)
	r.mu.Unlock()
	return nil, errors.New("no network in this test")
}

// Loading the pages and the settings cards must never call the network for Pollinations: its only
// outbound path is a chat request that the owner (or a light task) sends through the router.
func TestPagesAndCardsNeverCallPollinations(t *testing.T) {
	g := testGW(t)
	rt := &recordRT{}
	g.client = &http.Client{Transport: rt}
	for i := range g.Providers {
		if g.Providers[i].ID == pollProviderID {
			g.Providers[i].Enabled = true
		}
	}
	for _, p := range []string{"/", "/chat", "/api/version", "/api/status", "/api/pollinations", "/api/modelhealth", "/api/limit-bars", "/api/d/limit-bars", "/api/usage/today", "/api/inventory", "/api/d/health", "/api/features"} {
		w := httptest.NewRecorder()
		g.Handler().ServeHTTP(w, localReq("GET", "http://127.0.0.1"+p, nil))
	}
	for _, h := range rt.hosts {
		if strings.Contains(h, "pollinations") {
			t.Fatalf("a page or card called Pollinations: %v", rt.hosts)
		}
	}
	g.Models = map[string][]string{pollProviderID: {pollModel}}
	if len(g.candidates("auto-light")) != 1 {
		t.Fatal("enabled, it is a light-work candidate")
	}
}
