package app

// Pollinations Classic text API: free, anonymous, no key. Source of every number below:
// the provider's own APIDOCS.md (read on 2026-12-04):
//   - text: one request at a time, at least 45 seconds apart, at most 100 replies a day
//     (reset at 00:00 UTC), limits are per IP address;
//   - prompt at most 16,000 characters, reply at most 1,500 tokens;
//   - past the limit: 402 with a Retry-After header (429 for HEAD);
//   - "best effort": no uptime promise, limits and models can change.
// The limits are enforced here, before the request leaves the machine: a request that
// has to wait in the queue waits, it does not fail. The daily counter is separate,
// survives a restart, and is shown on the screen. The owner approved it as a provider and it
// ships ON (Dec 4, 6:30 PM, relayed by main), and it is never picked for strong work: its
// one model is a light one (tier 9). Nothing here sends a request by itself.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

const (
	pollProviderID   = "pollinations"
	pollAnonAccount  = "pollinations-anon"
	pollModel        = "openai-fast" // the only model its /models lists for the anonymous tier
	pollDailyCap     = 100
	pollMaxPromptLen = 16000
	pollMaxWaitSec   = 120
)

// pollMinGap is a little over the documented 45 seconds so clock skew never lands us under it.
var pollMinGap = 46 * time.Second

// pollSleep is replaced in tests.
var pollSleep = func(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

var (
	errPollDaily = errors.New("pollinations: الحد اليومي (100 رد) خلص")
	errPollBusy  = errors.New("pollinations: الطابور طويل")
	errPollLimit = errors.New("الموديل المجاني وصل حده — استنى شوية أو ضيف مفتاح")
)

type pollState struct {
	mu        sync.Mutex
	slot      chan struct{}
	loaded    bool
	day       string // UTC date the counter belongs to
	used      int
	lastStart time.Time
}

func isPollinationsProvider(p Provider) bool { return p.ID == pollProviderID }

// pollInFlight counts the requests holding the free provider's single slot right now.
// 166: the owner waited 91 s before the model was even called on a machine where the log
// showed no earlier request, so the answer to "who holds the slot" has to be readable.
var pollInFlight int64

func pollInFlightNow() int64 { return atomic.LoadInt64(&pollInFlight) }

func pollAnon() Account {
	return Account{ID: pollAnonAccount, Provider: pollProviderID, Label: "بدون حساب (مجهول)", Enabled: true}
}

func pollinationsDefault() Provider {
	return Provider{ID: pollProviderID, Name: "Pollinations (من غير حساب)", BaseURL: "https://text.pollinations.ai", Enabled: true, Keyless: true,
		LimitScope: "account", RotateAccounts: false, FreeFilter: "all", CooldownSec: 46, StaticModels: []string{pollModel},
		Terms: "limited", TermsURL: "https://github.com/pollinations/pollinations/blob/master/APIDOCS.md", TermsDate: "2026-12",
		Note:   "من غير مفتاح ولا حساب. حدوده الرسمية: 100 رد نص في اليوم (بيتصفّر 00:00 UTC)، وطلب واحد في المرة بفاصل 45 ثانية على الأقل، والـprompt لحد 16000 حرف والرد لحد 1500 token. البرنامج بيستنى في الطابور ومابيتخطاش الحدود. موديل خفيف بس (مش للكود)، وبدون ضمان تشغيل. بيبعت الـprompt لخدمتهم، فاستخدامه للطلبات الخفيفة بس (مش للكود ولا للبناء). تقدر تقفله من قايمة المزودين.",
		Signup: "https://github.com/pollinations/pollinations/blob/master/APIDOCS.md", Steps: "مفيش تسجيل ولا مفتاح: فعّل المزود من الإعدادات وخلاص. الرابط ده توثيقهم الرسمي.",
		Unlocks: "رد نصي مجاني من غير مفتاح للمهام الخفيفة."}
}

func (g *Gateway) pollFile() string { return filepath.Join(g.P.Data(), "pollinations.json") }

type pollSaved struct {
	Day       string `json:"day"`
	Used      int    `json:"used"`
	LastStart int64  `json:"last_start"` // unix nano of the end of the last call, so the 45 s gap survives a restart
}

// rolloverLocked loads the saved counter once and resets it on a new UTC day.
func (g *Gateway) pollRolloverLocked(now time.Time) {
	ps := &g.poll
	if !ps.loaded {
		var s pollSaved
		if readJSON(g.pollFile(), &s) == nil {
			ps.day, ps.used = s.Day, s.Used
			if s.LastStart > 0 {
				ps.lastStart = time.Unix(0, s.LastStart)
			}
		}
		ps.loaded = true
	}
	today := now.UTC().Format("2006-01-02")
	if ps.day != today {
		ps.day, ps.used = today, 0
	}
}

func pollNextReset(now time.Time) time.Time {
	u := now.UTC()
	return time.Date(u.Year(), u.Month(), u.Day()+1, 0, 0, 0, 0, time.UTC)
}

// pollWaitReporter tells the caller what the free provider is making it wait for, before
// the wait starts. The chat stream puts one in the request context so the owner sees
// "waiting for the free slot: 46 s" instead of a silent screen for a minute.
type pollWaitReporter func(sec int, why string)

type pollWaitKeyType struct{}

var pollWaitKey = pollWaitKeyType{}

// withPollWaitReporter attaches a reporter to a request context.
func withPollWaitReporter(ctx context.Context, f pollWaitReporter) context.Context {
	if f == nil {
		return ctx
	}
	return context.WithValue(ctx, pollWaitKey, f)
}

func pollWaitReporterFrom(ctx context.Context) pollWaitReporter {
	if f, ok := ctx.Value(pollWaitKey).(pollWaitReporter); ok {
		return f
	}
	return nil
}

// pollAcquire waits for the single slot and the 46 s gap, then spends one of the 100
// daily replies. The returned func frees the slot and must be called once the response
// has been read.
func (g *Gateway) pollAcquire(ctx context.Context) (rel func(), waited time.Duration, err error) {
	ps := &g.poll
	ps.mu.Lock()
	if ps.slot == nil {
		ps.slot = make(chan struct{}, 1)
	}
	g.pollRolloverLocked(g.now())
	if ps.used >= pollDailyCap {
		ps.mu.Unlock()
		return nil, 0, errPollDaily
	}
	slot := ps.slot
	ps.mu.Unlock()
	maxWait := time.Duration(pollMaxWaitSec) * time.Second
	if len(slot) > 0 {
		// another request holds the single free slot: say so instead of waiting silently
		if rep := pollWaitReporterFrom(ctx); rep != nil {
			rep(0, "queue")
		}
	}
	select {
	case slot <- struct{}{}:
	case <-ctx.Done():
		return nil, 0, ctx.Err()
	case <-time.After(maxWait):
		return nil, 0, errPollBusy
	}
	atomic.AddInt64(&pollInFlight, 1)
	release := func() {
		atomic.AddInt64(&pollInFlight, -1)
		ps.mu.Lock()
		ps.lastStart = g.now() // the 45 s gap counts from the end of a call, not its start
		writeJSON(g.pollFile(), pollSaved{Day: ps.day, Used: ps.used, LastStart: ps.lastStart.UnixNano()})
		ps.mu.Unlock()
		<-slot
	}
	ps.mu.Lock()
	g.pollRolloverLocked(g.now())
	wait := ps.lastStart.Add(pollMinGap).Sub(g.now())
	ps.mu.Unlock()
	if wait > 0 {
		if wait > maxWait {
			release()
			return nil, 0, errPollBusy
		}
		if rep := pollWaitReporterFrom(ctx); rep != nil {
			rep(int((wait+time.Second-1)/time.Second), "gap")
		}
		if err := pollSleep(ctx, wait); err != nil {
			release()
			return nil, 0, err
		}
		waited = wait // reported to the trace, so the 45 s gap is never counted as call time
	}
	ps.mu.Lock()
	g.pollRolloverLocked(g.now())
	if ps.used >= pollDailyCap {
		ps.mu.Unlock()
		release()
		return nil, 0, errPollDaily
	}
	ps.used++
	writeJSON(g.pollFile(), pollSaved{Day: ps.day, Used: ps.used, LastStart: ps.lastStart.UnixNano()})
	ps.mu.Unlock()
	return release, waited, nil
}

type pollBody struct {
	io.ReadCloser
	once sync.Once
	rel  func()
}

func (b *pollBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(b.rel)
	return err
}

// pollPost sends one OpenAI-style chat request, no Authorization header, through the limiter.
// pollPost sends the request, and retries the three answers that mean "not now" (402,
// 429, 503) with growing waits. After that it says the limit was reached in plain words
// instead of failing the run.
func (g *Gateway) pollPost(ctx context.Context, p Provider, req map[string]any) (*http.Response, time.Duration, error) {
	for attempt := 0; ; attempt++ {
		resp, waited, err := g.pollPostOnce(ctx, p, req)
		if err != nil {
			return nil, 0, err
		}
		switch resp.StatusCode {
		case 402, 429, 503:
			io.Copy(io.Discard, io.LimitReader(resp.Body, 8192))
			resp.Body.Close() // frees the slot before waiting
			if attempt >= 2 {
				return nil, 0, errPollLimit
			}
			select {
			case <-ctx.Done():
				return nil, 0, ctx.Err()
			case <-time.After(time.Duration(3*(attempt+1)) * time.Second):
			}
		default:
			return resp, waited, nil
		}
	}
}

func (g *Gateway) pollPostOnce(ctx context.Context, p Provider, req map[string]any) (*http.Response, time.Duration, error) {
	rel, waited, err := g.pollAcquire(ctx)
	if err != nil {
		return nil, 0, err
	}
	nb, _ := json.Marshal(req)
	rq, _ := http.NewRequestWithContext(ctx, "POST", baseURL(p, pollAnon())+"/openai", bytes.NewReader(nb))
	rq.Header.Set("Content-Type", "application/json")
	resp, err := g.client.Do(rq)
	if err != nil {
		rel()
		return nil, 0, err
	}
	resp.Body = &pollBody{ReadCloser: resp.Body, rel: rel}
	return resp, waited, nil
}

// pollPromptChars counts the characters the provider counts: messages and tools.
func pollPromptChars(req map[string]any) int {
	n := 0
	if ms, ok := req["messages"].([]any); ok {
		for _, m := range ms {
			if mm, ok := m.(map[string]any); ok {
				switch c := mm["content"].(type) {
				case string:
					n += len([]rune(c))
				default:
					b, _ := json.Marshal(c)
					n += len([]rune(string(b)))
				}
			}
		}
	}
	if t, ok := req["tools"]; ok {
		b, _ := json.Marshal(t)
		n += len([]rune(string(b)))
	}
	return n
}

// pollSkip handles the limiter's own refusals in the router: the request is not sent, the
// model is parked and the run moves on. It reports whether err was one of those.
func (g *Gateway) pollSkip(c candidate, err error) (string, bool) {
	switch {
	case errors.Is(err, errPollDaily):
		reset := pollNextReset(g.now())
		g.setCooldown(c.Prov, c.Acc, c.Model, reset.Sub(g.now()), false)
		g.mhNoteFail(c.Prov.ID, c.Model, "الحد اليومي 100 رد خلص، بيرجع 00:00 UTC")
		return "limit", true
	case errors.Is(err, errPollLimit):
		g.setCooldown(c.Prov, c.Acc, c.Model, pollMinGap, false)
		g.mhNoteFail(c.Prov.ID, c.Model, "الموديل المجاني وصل حده — استنى شوية أو ضيف مفتاح")
		return "limit", true
	case errors.Is(err, errPollBusy):
		g.setCooldown(c.Prov, c.Acc, c.Model, pollMinGap, false)
		g.mhNoteFail(c.Prov.ID, c.Model, "الطابور طويل (طلب واحد كل 45 ثانية)")
		return "limit", true
	}
	return "", false
}

func (g *Gateway) pollStatus() map[string]any {
	ps := &g.poll
	ps.mu.Lock()
	defer ps.mu.Unlock()
	now := g.now()
	g.pollRolloverLocked(now)
	next := ps.lastStart.Add(pollMinGap).Sub(now)
	if next < 0 {
		next = 0
	}
	enabled := false
	g.mu.Lock()
	for _, p := range g.Providers {
		if p.ID == pollProviderID {
			enabled = p.Enabled
		}
	}
	g.mu.Unlock()
	return map[string]any{"ok": true, "enabled": enabled, "used": ps.used, "cap": pollDailyCap, "remaining": pollDailyCap - ps.used,
		"next_slot_sec": int(next.Seconds()), "min_gap_sec": 45, "resets_at_utc": pollNextReset(now).Format("2006-01-02 15:04"),
		"model": pollModel, "max_prompt_chars": pollMaxPromptLen, "max_reply_tokens": 1500}
}

func (g *Gateway) registerPollinations(mux *http.ServeMux) {
	g.regAPI(mux, "/api/pollinations", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, g.pollStatus())
	})
}
