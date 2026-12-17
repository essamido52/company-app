package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Version and DefaultRepo can be set at build time:
//
//	-ldflags "-X companyapp/app.Version=0.3.0 -X companyapp/app.DefaultRepo=owner/repo"
var (
	Version     = "0.12.4"
	DefaultRepo = ""
	// NativeUI is "1" for the native (PySide6) build: it checks for -native release
	// assets only and never auto-applies updates (the desktop shell owns installs).
	NativeUI = ""
)

// assetNames lists the release assets this binary accepts for its OS, newest
// naming first. Zaynox releases ship Zaynox-<os>-amd64.zip; CompanyApp-* stays
// accepted so installs from before the rebrand keep updating through the
// transition release. Rafeeq uses its own names.
func assetNames() []string {
	base := "Zaynox"
	if Flavor == "rafeeq" {
		base = "Rafeeq"
	}
	if NativeUI == "1" {
		return []string{base + "-" + runtime.GOOS + "-amd64-native.zip"}
	}
	names := []string{base + "-" + runtime.GOOS + "-amd64.zip"}
	if Flavor != "rafeeq" {
		names = append(names, "CompanyApp-"+runtime.GOOS+"-amd64.zip") // pre-rebrand name
	}
	return names
}

// exeEntryNames lists the binary names accepted inside an update zip.
func exeEntryNames() []string {
	return []string{"Zaynox.exe", "Zaynox", "Rafeeq.exe", "Rafeeq", "CompanyApp.exe", "CompanyApp"}
}

// The update source is part of the build. A config file or a request body must
// not be able to move it: whoever can edit update.json could otherwise serve
// their own binary as an update. Tests and Enterprise builds set these before
// tests set the gateway's updateSrcOverride so a check can point at its own
// httptest server; a real build never does.
var (
	pinnedAPIBase = "https://api.github.com"
	pinnedWebBase = "https://github.com"
)

// pinUpdateBase returns the pinned base unless this gateway is a test one and the
// saved value is a real http(s) URL.
func (g *Gateway) pinUpdateBase(saved, pinned string) string {
	if !g.updateSrcOverride || saved == "" {
		return pinned
	}
	u, err := url.Parse(strings.TrimSpace(saved))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return pinned
	}
	return saved
}

type UpdateConfig struct {
	Repo       string `json:"repo"`
	Auto       bool   `json:"auto"`
	AutoSet    bool   `json:"auto_set,omitempty"`    // true once the user chose auto on or off with the current UI
	APIBase    string `json:"api_base,omitempty"`    // for tests or GitHub Enterprise
	WebBase    string `json:"web_base,omitempty"`    // for tests or GitHub Enterprise (the html site)
	ETagNative string `json:"etag_native,omitempty"` // ETag of the last releases-list poll (native path)
	// BlockedUntil is when the update source said checks may resume. It is saved so a
	// restart does not walk straight back into a 403.
	BlockedUntil string `json:"blocked_until,omitempty"`
	// CheckEveryMinutes is the owner's choice from the settings page: 5, 15, 30 or 60. It only
	// sets the floor of the FREE path (the atom feed). The API path keeps its 15-minute
	// floor whatever this says, because the API is what has a quota.
	CheckEveryMinutes int `json:"check_every_minutes,omitempty"`
}

// defaultEveryMinutes is the interval the app checks at when the owner has not chosen one.
// Mo's call: 5 minutes on the free atom feed. A zero on disk (old state file, cleared
// field, a save that never happened) is not an interval and falls back here too, instead
// of reaching the page as "بيفحص كل 0 دقايق".
const defaultEveryMinutes = 5

// everyMinutes is the chosen check interval. Anything that is not one of the offered
// values, including the zero an unset field leaves behind, is the default, never 0.
func (c UpdateConfig) everyMinutes() int {
	switch c.CheckEveryMinutes {
	case 5, 15, 30, 60:
		return c.CheckEveryMinutes
	}
	return defaultEveryMinutes
}

type UpdateInfo struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Available bool   `json:"available"`
	Notes     string `json:"notes"`
	Repo      string `json:"repo"`
	Error     string `json:"error,omitempty"`
	CheckedAt string `json:"checked_at"`
	// State is the live apply step ("downloading / staging / restarting / why it
	// failed") so the install is visible instead of silent.
	State string `json:"state,omitempty"`
	// RateLimited says the source is throttling us: not a fault the user has to fix, just
	// a pause, so the panel says when the next check is instead of showing an error.
	RateLimited bool   `json:"rate_limited,omitempty"`
	NextCheck   string `json:"next_check,omitempty"`
	Message     string `json:"message,omitempty"`
	// CheckMode says which path the last check used: "feed" is the atom feed, a static page
	// that costs no API quota, "api" is the fallback. The panel says which one is live, so
	// the owner is never told a cadence the app is not actually keeping.
	CheckMode  string `json:"check_mode,omitempty"`
	CheckEvery int    `json:"check_every,omitempty"`
	zipURL     string
	sumURL     string
}

func (g *Gateway) updateCfgPath() string { return filepath.Join(g.P.Config(), "update.json") }

func (g *Gateway) loadUpdateCfg() UpdateConfig {
	c := UpdateConfig{Repo: DefaultRepo, APIBase: pinnedAPIBase, WebBase: pinnedWebBase, Auto: true}
	if b, err := os.ReadFile(g.updateCfgPath()); err == nil {
		var f struct {
			Repo              string `json:"repo"`
			Auto              *bool  `json:"auto"`
			AutoSet           bool   `json:"auto_set"`
			APIBase           string `json:"api_base"`
			WebBase           string `json:"web_base"`
			ETagNative        string `json:"etag_native"`
			BlockedUntil      string `json:"blocked_until"`
			CheckEveryMinutes int    `json:"check_every_minutes"`
		}
		if json.Unmarshal(b, &f) == nil {
			if r := strings.TrimSpace(f.Repo); r != "" {
				if parts := strings.Split(r, "/"); len(parts) == 2 && parts[0] != "" && parts[1] != "" {
					if DefaultRepo == "" || r == DefaultRepo {
						c.Repo = r
					} // a hand-edited config cannot move the update source away from the pinned repo
				} // a malformed saved repo (old UI, typo) must not break updates: keep the build default
			}
			// Pinned, like the repo above: a hand-edited update.json cannot point
			// the updater at another host. Only a test override gets through.
			c.APIBase = g.pinUpdateBase(f.APIBase, pinnedAPIBase)
			c.WebBase = g.pinUpdateBase(f.WebBase, pinnedWebBase)
			if f.ETagNative != "" {
				c.ETagNative = f.ETagNative
			}
			if f.BlockedUntil != "" {
				c.BlockedUntil = f.BlockedUntil
			}
			switch f.CheckEveryMinutes {
			case 5, 15, 30, 60:
				c.CheckEveryMinutes = f.CheckEveryMinutes
			}
			// updates always auto-install (zero clicks is a hard requirement);
			// any saved auto=false comes from an old UI and is ignored on purpose
			_ = f.Auto
		}
	}
	return c
}

func (g *Gateway) saveUpdateCfg(c UpdateConfig) error {
	// The source never goes into the file in a real build, so it cannot be
	// rewritten there either.
	if !g.updateSrcOverride {
		c.APIBase, c.WebBase = "", ""
	}
	os.MkdirAll(g.P.Config(), 0o755)
	b, _ := json.MarshalIndent(c, "", " ")
	return os.WriteFile(g.updateCfgPath(), b, 0o644)
}

var semRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)`)

// newer reports whether a is a higher version than b.
//
// 164: only names that really carry vX.Y.Z are compared. A name with no numbers at all
// ("", "native-win-x", a branch name) is never newer than anything, in either direction:
// an unreadable tag must not look like an upgrade and must not crash the check.
func newer(a, b string) bool {
	ma, mb := semRe.FindStringSubmatch(a), semRe.FindStringSubmatch(b)
	if ma == nil || mb == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(ma[i])
		y, _ := strconv.Atoi(mb[i])
		if x != y {
			return x > y
		}
	}
	return false
}

var repoRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// updateNetMsg is what the user sees for a network/DNS failure instead of a raw error.
const updateNetMsg = "مفيش نت أو الـDNS واقع دلوقتي. هراجع لوحدي كل شوية وأثبّت التحديث أول ما النت يرجع."

// isNetErr reports whether err is a connectivity problem (DNS, refused, timeout),
// not a server or data problem.
func isNetErr(err error) bool {
	var de *net.DNSError
	if errors.As(err, &de) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	// The OS error number, not the text. Windows says "connectex: No connection could be
	// made because the target machine actively refused it" where Linux says "connection
	// refused", so matching text left the owner staring at a raw dial error on the one
	// platform he actually runs. syscall.ECONNREFUSED and friends carry the WSA numbers on
	// Windows, so errors.Is classifies both platforms with no build tags.
	for _, target := range []error{syscall.ECONNREFUSED, syscall.ECONNRESET, syscall.ENETUNREACH, syscall.EHOSTUNREACH, syscall.ETIMEDOUT} {
		if errors.Is(err, target) {
			return true
		}
	}
	s := err.Error()
	for _, frag := range []string{"no such host", "connection refused", "actively refused", "network is unreachable", "unreachable host", "no route to host", "connection reset", "connection was aborted", "i/o timeout"} {
		if strings.Contains(s, frag) {
			return true
		}
	}
	return false
}

// dohEndpoints are public DNS-over-HTTPS resolvers used only when the system DNS fails.
var dohEndpoints = []string{"https://1.1.1.1/dns-query", "https://dns.google/resolve"}

// dohLookup resolves host to IPv4 addresses through DNS-over-HTTPS.
func dohLookup(host string) ([]string, error) {
	return dohLookupVia(dohEndpoints, host)
}

func dohLookupVia(endpoints []string, host string) ([]string, error) {
	var lastErr error = errors.New("مفيش مصدر DoH")
	for _, ep := range endpoints {
		c := &http.Client{Timeout: 8 * time.Second}
		req, _ := http.NewRequest("GET", ep+"?name="+url.QueryEscape(host)+"&type=A", nil)
		req.Header.Set("Accept", "application/dns-json")
		resp, err := c.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		var r struct {
			Answer []struct {
				Data string `json:"data"`
			} `json:"Answer"`
		}
		json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&r)
		resp.Body.Close()
		var ips []string
		for _, a := range r.Answer {
			if ip := net.ParseIP(a.Data); ip != nil && ip.To4() != nil {
				ips = append(ips, a.Data)
			}
		}
		if len(ips) > 0 {
			return ips, nil
		}
		lastErr = errors.New("الـDoH رجّع من غير عناوين")
	}
	return nil, lastErr
}

// updCheckTimeout is the hard total deadline for one update CHECK (fast path + API
// call). A check must never hang the UI or the loop: on a stalled connection it
// fails with a visible error and the next pass retries. Downloads get their own,
// much longer budget in ApplyUpdate.
var updCheckTimeout = 20 * time.Second

// updFeedTimeout is the budget for the free atom feed. It is a static page on the web CDN,
// not the rate-limited API, so it gets a longer one: on a slow line 20 seconds cut it and
// the app fell back to the API, which the owner saw as "the atom feed is not available".
var updFeedTimeout = 60 * time.Second

// updTransport dials normally, but when the system DNS cannot resolve a host it retries
// through DNS-over-HTTPS, so a broken local DNS never blocks updates. TLS still verifies
// the certificate against the original host name. Every phase has a hard timeout.
var updTransport = func() *http.Transport {
	tr, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		tr = &http.Transport{}
	} else {
		tr = tr.Clone()
	}
	d := &net.Dialer{Timeout: 10 * time.Second}
	tr.TLSHandshakeTimeout = 10 * time.Second
	tr.ResponseHeaderTimeout = 15 * time.Second
	tr.ExpectContinueTimeout = time.Second
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if offlineReplay.Load() {
			return nil, errOfflineReplay
		}
		conn, err := d.DialContext(ctx, network, addr)
		if err == nil || !isNetErr(err) {
			return conn, err
		}
		host, port, serr := net.SplitHostPort(addr)
		if serr != nil || net.ParseIP(host) != nil {
			return conn, err
		}
		ips, lerr := dohLookup(host)
		if lerr != nil {
			return conn, err
		}
		for _, ip := range ips {
			if c2, e2 := d.DialContext(ctx, network, net.JoinHostPort(ip, port)); e2 == nil {
				return c2, nil
			}
		}
		return conn, err
	}
	return tr
}()

func httpGet(u string, max int64) ([]byte, error) {
	return httpGetTimeout(u, max, 5*time.Minute)
}

func httpGetTimeout(u string, max int64, total time.Duration) ([]byte, error) {
	c := &http.Client{Timeout: total, Transport: updTransport}
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", "CompanyApp-updater")
	req.Header.Set("Accept", "application/vnd.github+json, application/octet-stream")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("السيرفر رد بـ %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, errors.New("الملف أكبر من المسموح")
	}
	return b, nil
}

// latestTagFast resolves /releases/latest on the web site once, without following the redirect
// and without touching the rate-limited API, and returns the tag it points at.
// Returns "" when the configured API is not the public GitHub one (tests, Enterprise),
// so those setups keep using the API path directly.
func latestTagFast(cfg UpdateConfig) (string, error) {
	if strings.TrimSuffix(cfg.APIBase, "/") != "https://api.github.com" || strings.Contains(cfg.WebBase, "127.0.0.1") || strings.Contains(cfg.WebBase, "localhost") {
		return "", errors.New("الفحص السريع شغال مع github.com بس")
	}
	c := &http.Client{Timeout: updCheckTimeout, Transport: updTransport, CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequest("GET", strings.TrimSuffix(cfg.WebBase, "/")+"/"+cfg.Repo+"/releases/latest", nil)
	req.Header.Set("User-Agent", "CompanyApp-updater")
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode < 300 || resp.StatusCode >= 400 {
		return "", fmt.Errorf("رد غير متوقع %d", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	i := strings.LastIndex(loc, "/tag/")
	if i < 0 {
		return "", errors.New("الرد مفيهوش رقم نسخة")
	}
	return loc[i+5:], nil
}

// The update source is GitHub, and an unauthenticated client gets 60 API requests an hour.
// A check every minute locked this app out of its own update path inside the hour, so:
//   - the automatic floor is 15 minutes plus jitter (never faster),
//   - a 403/429 stops checks until the source says they may resume (saved, survives restart),
//   - the normal path is a conditional request (ETag) or the atom feed, both free.
const (
	updateCheckFloor  = 15 * time.Minute
	updateCheckJitter = 2 * time.Minute
	// the free path (atom feed) may run at the owner's chosen cadence; its jitter is smaller
	// because the base interval is
	updateFeedJitter  = 1 * time.Minute
	rateLimitFallback = 30 * time.Minute // no usable header: wait this long
	rateLimitMax      = 90 * time.Minute // never stop checking longer than this
)

// errReleasesUnknown means "we could not find out", which is not the same as "there is no
// release": an empty or all-404 candidate list must never be reported as "you are current".
var errReleasesUnknown = errors.New("مفيش معلومات مؤكدة عن النسخ دلوقتي")

// checksBlockedUntil is when checks may resume, or zero when they may run now.
func (g *Gateway) checksBlockedUntil() time.Time {
	cfg := g.loadUpdateCfg()
	if cfg.BlockedUntil == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, cfg.BlockedUntil)
	if err != nil || !t.After(time.Now()) {
		return time.Time{}
	}
	return t
}

// blockChecks records the pause the source asked for, from its own headers.
func (g *Gateway) blockChecks(resp *http.Response, now time.Time) time.Time {
	until := now.Add(rateLimitFallback)
	if ra := strings.TrimSpace(resp.Header.Get("Retry-After")); ra != "" {
		if secs, err := strconv.Atoi(ra); err == nil && secs > 0 {
			until = now.Add(time.Duration(secs) * time.Second)
		} else if t, err := http.ParseTime(ra); err == nil && t.After(now) {
			until = t
		}
	}
	if reset := strings.TrimSpace(resp.Header.Get("X-RateLimit-Reset")); reset != "" {
		if secs, err := strconv.ParseInt(reset, 10, 64); err == nil {
			if t := time.Unix(secs, 0); t.After(now) {
				until = t.Add(time.Minute) // a little slack after the window resets
			}
		}
	}
	if until.Sub(now) > rateLimitMax {
		until = now.Add(rateLimitMax)
	}
	cfg := g.loadUpdateCfg()
	cfg.BlockedUntil = until.Format(time.RFC3339)
	g.saveUpdateCfg(cfg)
	g.logCheckLine("check paused until " + until.Format("15:04") + " (rate limit " + resp.Status + ")")
	return until
}

// rateLimitNote is what the panel shows instead of a fault: a pause with a time.
func rateLimitNote(until time.Time) string {
	return "GitHub بيحدّ عدد الطلبات مؤقتًا. الفحص الجاي الساعة " + until.Format("15:04") + "، ومفيش حاجة محتاجة منك."
}

// nextCheckDelay is how long the loop waits before the next automatic check.
func (g *Gateway) nextCheckDelay(info UpdateInfo) time.Duration {
	if until := g.checksBlockedUntil(); !until.IsZero() {
		if d := time.Until(until); d > 0 {
			// a clock that jumped (or a reset header with a wild time) must not park the
			// updater for hours or days: the owner would sit on an old build with nothing
			// on screen explaining the wait
			if d > rateLimitMax {
				d = rateLimitMax
			}
			return d + 5*time.Second
		}
	}
	if info.Error != "" && !info.RateLimited {
		return updateCheckBackoff
	}
	base, jitter := updateCheckFloor, updateCheckJitter
	if info.CheckMode == "feed" {
		// the feed is a static page: the owner's choice is the floor, and no quota is spent
		if n := g.loadUpdateCfg().everyMinutes(); n > 0 {
			base = time.Duration(n) * time.Minute
		}
		jitter = updateFeedJitter
	}
	if base < jitter {
		base = jitter
	}
	// jitter keeps every copy of the app from hitting the source in the same second
	return base + time.Duration(time.Now().UnixNano()%int64(jitter))
}

// CheckUpdate answers from a short cache so UI polls never hit the network, and keeps a
// pending update visible (up to 15 minutes) instead of re-hitting the API on every check.
// A POST on the settings page forces a fresh network check.
func (g *Gateway) CheckUpdate() UpdateInfo {
	return g.checkUpdate(false)
}

func (g *Gateway) checkUpdate(force bool) UpdateInfo {
	// one network check at a time: the automatic loop and a page (or two instances of it)
	// can ask at the same instant, and two requests where one would do is how a 60/hour
	// budget disappears
	g.mu.Lock()
	last, at := g.lastUpdate, g.lastCheckAt
	g.mu.Unlock()
	// Paused by the source: answer from what we know, never call out. A pending update stays
	// installable, which is the whole point: rate limiting must not block an install.
	if until := g.checksBlockedUntil(); !until.IsZero() {
		info := last
		info.Current = Version
		info.Error = ""
		info.RateLimited = true
		info.NextCheck = until.Format("15:04")
		info.Message = rateLimitNote(until)
		info.CheckedAt = last.CheckedAt
		if info.Available {
			info.Message = "في نسخة جديدة " + info.Latest + " جاهزة للتثبيت. " + info.Message
		}
		return info
	}
	if !force && !at.IsZero() {
		if last.Available && newer(last.Latest, Version) && time.Since(at) < 15*time.Minute {
			return last // a known update stays visible and installs without more network calls
		}
		if time.Since(at) < updateCheckFloor {
			return last // UI polls read the cache; the network floor is minutes, not seconds
		}
	}
	info := g.checkUpdateNet()
	if info.Error != "" && last.Available && newer(last.Latest, Version) {
		// the network check failed but we already know about an update: keep it visible
		info.Available, info.Latest, info.Notes, info.zipURL, info.sumURL = true, last.Latest, last.Notes, last.zipURL, last.sumURL
	}
	g.mu.Lock()
	g.lastUpdate, g.lastCheckAt = info, time.Now()
	g.mu.Unlock()
	return info
}

// logCheckLine writes a check line only when it differs from the last one, plus one
// heartbeat per hour, so real events (apply/swap/restart) are never buried.
func (g *Gateway) logCheckLine(line string) {
	g.mu.Lock()
	changed := line != g.lastCheckLine || time.Since(g.lastCheckLogAt) > time.Hour
	if changed {
		g.lastCheckLine, g.lastCheckLogAt = line, time.Now()
	}
	g.mu.Unlock()
	if changed {
		g.updateLog(line)
	}
}

type ghAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

type ghRelease struct {
	Tag    string    `json:"tag_name"`
	Body   string    `json:"body"`
	Assets []ghAsset `json:"assets"`
}

// atomWinbuildHints reads the public atom feed (github.com/<owner>/<repo>/releases.atom,
// served by the web CDN, NOT the rate-limited API) and returns the winbuild-N numbers in
// it, taken from the entry links (.../releases/tag/<tag>), highest first. winbuild-N is a
// HINT that native-win-N may exist (1:1 pairing, except winbuild-6 which has no release).
func atomWinbuildHints(b []byte) []int { return atomTagNums(b, "winbuild-") }

// tagSuffixNum reads the release number out of a tag suffix. The number is the FIRST run
// of digits, and anything after it is a re-release suffix that does not change the number:
// "144q" -> 144, "144ab" -> 144, "145" -> 145, "144" -> 144. A suffix with no digits at
// all is not a number, so the caller treats it as unknown instead of guessing.
func tagSuffixNum(s string) (int, bool) {
	m := tagNumRe.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

var tagNumRe = regexp.MustCompile(`(\d+)`)

// atomTagNums reads the release tags in the atom feed that start with prefix, highest first.
func atomTagNums(b []byte, prefix string) []int {
	var feed struct {
		Entries []struct {
			Links []struct {
				Href string `xml:"href,attr"`
			} `xml:"link"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal(b, &feed); err != nil {
		return nil
	}
	seen := map[int]bool{}
	var nums []int
	marker := "/releases/tag/" + prefix
	for _, e := range feed.Entries {
		for _, l := range e.Links {
			i := strings.LastIndex(l.Href, marker)
			if i < 0 {
				continue
			}
			n, ok := tagSuffixNum(l.Href[i+len(marker):])
			if ok && !seen[n] {
				seen[n] = true
				nums = append(nums, n)
			}
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(nums)))
	return nums
}

// atomTagNames is atomTagNums for callers that need the tag as published: the number
// orders them, but the name is what the API and the download URLs are asked for. A
// re-release tag ("native-win-144q") only exists under its own name, so rebuilding it as
// "native-win-144" from the number is a 404 — that is the bug this returns the name for.
func atomTagNames(b []byte, prefix string) []string {
	var feed struct {
		Entries []struct {
			Links []struct {
				Href string `xml:"href,attr"`
			} `xml:"link"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal(b, &feed); err != nil {
		return nil
	}
	type named struct {
		tag string
		num int
	}
	seen := map[string]bool{}
	var all []named
	marker := "/releases/tag/" + prefix
	for _, e := range feed.Entries {
		for _, l := range e.Links {
			i := strings.LastIndex(l.Href, marker)
			if i < 0 {
				continue
			}
			suffix := l.Href[i+len(marker):]
			if k := strings.IndexAny(suffix, "/?#"); k >= 0 {
				suffix = suffix[:k]
			}
			if suffix == "" || seen[prefix+suffix] {
				continue
			}
			n, ok := tagSuffixNum(suffix)
			if !ok {
				continue
			}
			seen[prefix+suffix] = true
			all = append(all, named{prefix + suffix, n})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].num > all[j].num })
	out := make([]string, 0, len(all))
	for _, a := range all {
		out = append(out, a.tag)
	}
	return out
}

// atomNativeNewest is the highest native-win-N the feed lists. The feed is a static page on
// the web CDN, so this poll spends no API quota: it is the whole point of the frequent path.
func (g *Gateway) atomNativeNewest(cfg UpdateConfig) (int, error) {
	_, n, err := g.atomNativeNewestTag(cfg)
	return n, err
}

// atomNativeNewestTag is atomNativeNewest with the tag exactly as published, because a
// re-release is only reachable under its own name (native-win-144q, not native-win-144).
func (g *Gateway) atomNativeNewestTag(cfg UpdateConfig) (string, int, error) {
	url := strings.TrimSuffix(cfg.WebBase, "/") + "/" + cfg.Repo + "/releases.atom"
	b, err := httpGetTimeout(url, 4<<20, updFeedTimeout)
	if err != nil {
		return "", 0, err
	}
	tags := atomTagNames(b, "native-win-")
	if len(tags) == 0 {
		return "", 0, errReleasesUnknown // an empty feed is "we do not know", not "no release"
	}
	n, ok := nativeTagNum(tags[0])
	if !ok {
		return "", 0, errReleasesUnknown
	}
	return tags[0], n, nil
}

// apiReleaseByTag asks the API about ONE release. This only runs when the feed shows a tag
// this build does not know, so it costs one request per release, never one per check.
func (g *Gateway) apiReleaseByTag(cfg UpdateConfig, tag string) (ghRelease, error) {
	u := cfg.APIBase + "/repos/" + cfg.Repo + "/releases/tags/" + url.PathEscape(tag)
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", "CompanyApp-updater")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := (&http.Client{Timeout: updCheckTimeout, Transport: updTransport}).Do(req)
	if err != nil {
		return ghRelease{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 403 || resp.StatusCode == 429 {
		g.blockChecks(resp, time.Now()) // the source asked us to wait: honour it here too
		return ghRelease{}, errors.New("rate limited")
	}
	if resp.StatusCode != 200 {
		return ghRelease{}, errors.New("الرد " + resp.Status)
	}
	var rel ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rel); err != nil {
		return ghRelease{}, err
	}
	return rel, nil
}

// checkUpdateFeed is the frequent path the owner asked for: poll the atom feed, and only
// when it shows a tag this build does not know ask the API for the asset details. When
// allowAPI is false (the API is paused by a 403/429) the details come from the download
// URLs with HEAD probes instead, which is free as well. ok=false means the feed itself
// failed, so the caller uses the API path and its 15-minute floor.
func (g *Gateway) checkUpdateFeed(cfg UpdateConfig, info UpdateInfo, allowAPI bool) (UpdateInfo, bool) {
	newestTag, newest, err := g.atomNativeNewestTag(cfg)
	if err != nil {
		return info, false
	}
	info.CheckMode = "feed"
	info.CheckEvery = cfg.everyMinutes()
	if cur, ok := nativeTagNum(Version); ok && newest <= cur {
		return info, true // nothing newer than what runs here: no API call, no quota spent
	}
	// 164: the tag as published. Rebuilding it from the number turned native-win-144q into
	// native-win-144, and the API and the download then answered 404 for a release that exists.
	tag := newestTag
	// the same tag we resolved a moment ago: reuse that answer instead of asking again
	g.mu.Lock()
	last, at := g.lastUpdate, g.lastCheckAt
	g.mu.Unlock()
	if last.Latest == tag && !at.IsZero() && time.Since(at) < 30*time.Minute {
		out := last
		out.Current, out.CheckMode, out.CheckEvery = Version, "feed", cfg.everyMinutes()
		out.Error = ""
		return out, true
	}
	if allowAPI {
		if rel, err := g.apiReleaseByTag(cfg, tag); err == nil {
			out := g.pickNativeRelease(info, []ghRelease{rel})
			out.CheckMode = "feed"
			return out, true
		}
	}
	if rels, err := g.fetchReleasesAtom(cfg); err == nil {
		out := g.pickNativeRelease(info, rels)
		out.CheckMode = "feed"
		return out, true
	}
	// the feed knows a release we cannot describe yet (the workflow may still be uploading,
	// or the API is paused). Say that plainly and look again next time, never "you are current".
	info.Latest = tag
	info.Message = "ظهرت نسخة " + tag + " على المصدر، وبنحضر تفاصيلها. هحاول تاني بعد شوية."
	return info, true
}

// fetchReleasesAtom: hint candidates from the atom feed plus current+1..current+6, then
// PROBE each candidate's real download URL (HEAD, no API, not rate-limited) highest
// first, and keep only a release whose zip AND .sha256 really exist (200/302). Never
// offers a 404 link.
func (g *Gateway) fetchReleasesAtom(cfg UpdateConfig) ([]ghRelease, error) {
	url := strings.TrimSuffix(cfg.WebBase, "/") + "/" + cfg.Repo + "/releases.atom"
	// 164: the tags the feed publishes come first, with their real names (a re-release is
	// native-win-144q, and only that name answers). The synthesised native-win-N candidates
	// from the winbuild hints and from current+1..current+6 stay as the fallback they were.
	var tags []string
	seenTag := map[string]bool{}
	addTag := func(t string) {
		if t == "" || seenTag[t] {
			return
		}
		if _, ok := nativeTagNum(t); !ok {
			return
		}
		seenTag[t] = true
		tags = append(tags, t)
	}
	if b, err := httpGetTimeout(url, 4<<20, updFeedTimeout); err == nil {
		for _, t := range atomTagNames(b, "native-win-") {
			addTag(t)
		}
		for _, n := range atomWinbuildHints(b) {
			addTag("native-win-" + strconv.Itoa(n))
		}
	}
	if cur, ok := nativeTagNum(Version); ok {
		for m := cur + 1; m <= cur+6; m++ {
			addTag("native-win-" + strconv.Itoa(m))
		}
	}
	if len(tags) == 0 {
		return nil, errReleasesUnknown
	}
	sort.SliceStable(tags, func(i, j int) bool {
		ni, _ := nativeTagNum(tags[i])
		nj, _ := nativeTagNum(tags[j])
		return ni > nj
	})
	base := strings.TrimSuffix(cfg.WebBase, "/") + "/" + cfg.Repo + "/releases/download/"
	for _, tag := range tags {
		var rel ghRelease
		okAll := true
		for _, name := range assetNames() {
			zipURL := base + tag + "/" + name
			sumURL := zipURL + ".sha256"
			if !assetExists(zipURL) || !assetExists(sumURL) {
				okAll = false
				break
			}
			rel.Tag = tag
			rel.Assets = append(rel.Assets, ghAsset{Name: name, URL: zipURL}, ghAsset{Name: name + ".sha256", URL: sumURL})
		}
		if okAll {
			return []ghRelease{rel}, nil
		}
	}
	// every candidate answered 404: we do not know whether a release exists, and saying
	// "no release" here was wrong (a release can be published seconds later)
	return nil, errReleasesUnknown
}

// assetExists reports whether a release download URL really serves a file: HEAD without
// following redirects; 200 or any redirect to the asset counts, 404 does not.
func assetExists(u string) bool {
	c := &http.Client{Timeout: updCheckTimeout, Transport: updTransport, CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequest("HEAD", u, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", "CompanyApp-updater")
	resp, err := c.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 200 || resp.StatusCode == 301 || resp.StatusCode == 302 || resp.StatusCode == 303 || resp.StatusCode == 307 || resp.StatusCode == 308
}

type cand struct {
	tag, body, zipURL, sumURL string
}

// pickNativeRelease applies the newest-native-asset rule to a release list and fills info.
func (g *Gateway) pickNativeRelease(info UpdateInfo, rels []ghRelease) UpdateInfo {
	var best *cand
	newerTag := "" // newest release that is newer than this build, whatever assets it ships
	for _, rel := range rels {
		if tagBetter(rel.Tag, Version) && (newerTag == "" || tagBetter(rel.Tag, newerTag)) {
			newerTag = rel.Tag
		}
		var zipURL, sumURL string
		for _, a := range rel.Assets {
			for _, n := range assetNames() {
				switch a.Name {
				case n:
					zipURL = a.URL
				case n + ".sha256":
					sumURL = a.URL
				}
			}
		}
		if zipURL == "" {
			continue
		}
		c := cand{rel.Tag, rel.Body, zipURL, sumURL}
		if best == nil || tagBetter(c.tag, best.tag) {
			b := c
			best = &b
		}
	}
	if best == nil {
		// A newer release can exist with no asset for this OS (the published
		// releases ship Zaynox-windows-amd64-native.zip only). Reporting "no
		// newer version" there is wrong: it hid the real reason the check found
		// nothing to install. Name the release and the asset it is missing.
		if newerTag != "" {
			info.Latest = strings.TrimPrefix(newerTag, "v")
			info.Error = "النسخة " + info.Latest + " موجودة على GitHub، بس مفيش فيها ملف لـ" + runtime.GOOS + " (" + assetNames()[0] + ")، فمفيش حاجة تتنزّل على الجهاز ده."
		}
		return info
	}
	info.Latest, info.Notes = strings.TrimPrefix(best.tag, "v"), best.body
	if best.tag != "v"+Version && best.tag != Version && tagBetter(best.tag, Version) {
		info.Available = true
		info.zipURL, info.sumURL = best.zipURL, best.sumURL
	}
	return info
}

// checkUpdateNetNative looks at the releases list (not just /releases/latest, which
// skips prereleases) and reports the newest release that ships a -native asset. It never
// points at the classic web-app zip: the native shell would not be able to apply it.
func (g *Gateway) checkUpdateNetNative(cfg UpdateConfig, info UpdateInfo) UpdateInfo {
	// Single flight, not just a lock: the loop, a page and a second window can all ask at
	// the same instant. A plain mutex would still send one request each, in a queue, and
	// that is how the 60-per-hour unauthenticated budget disappears. A caller that arrives
	// while a check is running waits for that check and reuses its answer.
	g.checkMu.Lock()
	if f := g.checkFlight; f != nil {
		g.checkMu.Unlock()
		<-f.done
		return f.res
	}
	f := &updateCheckFlight{done: make(chan struct{})}
	g.checkFlight = f
	g.checkMu.Unlock()

	res := g.checkUpdateNetOnce(cfg, info)

	g.checkMu.Lock()
	f.res = res
	g.checkFlight = nil
	g.checkMu.Unlock()
	close(f.done)
	return res
}

// updateCheckFlight is one in-progress network check that other callers can wait on.
type updateCheckFlight struct {
	done chan struct{}
	res  UpdateInfo
}

func (g *Gateway) checkUpdateNetOnce(cfg UpdateConfig, info UpdateInfo) UpdateInfo {
	if out, ok := g.checkUpdateFeed(cfg, info, true); ok {
		return out
	}
	info.CheckMode = "api"
	info.CheckEvery = cfg.everyMinutes()
	req, _ := http.NewRequest("GET", cfg.APIBase+"/repos/"+cfg.Repo+"/releases?per_page=10", nil)
	req.Header.Set("User-Agent", "CompanyApp-updater")
	req.Header.Set("Accept", "application/vnd.github+json")
	if cfg.ETagNative != "" {
		req.Header.Set("If-None-Match", cfg.ETagNative) // 304 = nothing new, and does not burn the rate limit
	}
	resp, err := (&http.Client{Timeout: updCheckTimeout, Transport: updTransport}).Do(req)
	if err != nil { // show the REAL error text, then try the atom feed before giving up
		rels, ferr := g.fetchReleasesAtom(cfg)
		if ferr == nil {
			return g.pickNativeRelease(info, rels)
		}
		if isNetErr(err) {
			info.Error = updateNetMsg + " (" + redact(err.Error()) + ")"
		} else {
			info.Error = "مقدرتش أوصل لمصدر التحديث: " + redact(err.Error())
		}
		return info
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified { // no new releases since the last poll
		g.mu.Lock()
		last := g.lastUpdate
		g.mu.Unlock()
		last.Error, last.CheckedAt = "", info.CheckedAt
		last.Current = info.Current
		return last
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		// Rate limit is a pause, not a fault. Record when we may try again, then use the
		// atom feed (served by the web CDN, not the API) for this one check.
		until := g.blockChecks(resp, time.Now())
		info.RateLimited = true
		info.NextCheck = until.Format("15:04")
		info.Message = rateLimitNote(until)
		rels, ferr := g.fetchReleasesAtom(cfg)
		if ferr == nil {
			out := g.pickNativeRelease(info, rels)
			out.RateLimited, out.NextCheck = true, info.NextCheck
			if out.Available {
				out.Message = "في نسخة جديدة " + out.Latest + " جاهزة للتثبيت. " + info.Message
			}
			return out
		}
		info.Error = "" // nothing for the user to fix, and nothing broken
		if !errors.Is(ferr, errReleasesUnknown) {
			info.Message = rateLimitNote(until) + " (والـatom feed مردش: " + redact(ferr.Error()) + ")"
		}
		return info
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		// The owner saw this one: the status line arrives, then the body stalls and the old
		// message said "the source replied 200 OK", which explains nothing. A body that
		// times out or gets cut is a network problem, so say that and retry by itself.
		if isNetErr(err) {
			info.Error = updateNetMsg
		} else {
			info.Error = "الرد من مصدر التحديث اتقطع وأنا بقراه: " + redact(err.Error()) + " — هراجع لوحدي كل شوية"
		}
		return info
	}
	if resp.StatusCode != 200 {
		info.Error = "مصدر التحديث رد " + resp.Status + " من " + cfg.APIBase + "/repos/" + cfg.Repo + "/releases"
		return info
	}
	if et := resp.Header.Get("ETag"); et != "" && et != cfg.ETagNative {
		cfg.ETagNative = et
		g.saveUpdateCfg(cfg)
	}
	var rels []ghRelease
	if err := json.Unmarshal(b, &rels); err != nil {
		info.Error = "رد مصدر التحديث مش مفهوم"
		return info
	}
	return g.pickNativeRelease(info, rels)
}

// tagBetter reports whether release tag a is newer than tag/version b.
// Native builds tag native-win-N (numeric); classic builds tag vX.Y.Z (semver).
// Mixed schemes: a native-win-N tag counts as newer only against another
// native-win tag; a current build without a native-win tag (unversioned dev
// build) treats any native-win tag as newer.
func tagBetter(a, b string) bool {
	if an, ok := nativeTagNum(a); ok {
		if bn, ok2 := nativeTagNum(b); ok2 {
			return an > bn
		}
		return true // b is a semver/unversioned build: any native-win tag is newer
	}
	return newer(a, b)
}

// nativeTagNum extracts N from a native-win-N tag, including a re-release suffix:
// native-win-144q -> 144, native-win-145 -> 145, native-win-144 -> 144. A tag with no
// digits is not a number (ok=false), so it is never treated as newer than anything.
func nativeTagNum(tag string) (int, bool) {
	const p = "native-win-"
	if !strings.HasPrefix(tag, p) {
		return 0, false
	}
	return tagSuffixNum(strings.TrimPrefix(tag, p))
}

func (g *Gateway) checkUpdateNet() (info UpdateInfo) {
	defer func() {
		line := fmt.Sprintf("check: current=%s latest=%s available=%v error=%q",
			info.Current, info.Latest, info.Available, info.Error)
		g.logCheckLine(line)
	}()
	cfg := g.loadUpdateCfg()
	info = UpdateInfo{Current: Version, Repo: cfg.Repo, CheckedAt: time.Now().Format("15:04")}
	if !repoRe.MatchString(cfg.Repo) {
		info.Error = "مصدر التحديث لسه مش متحدد (اسم الـ repo على GitHub)"
		return info
	}
	if NativeUI == "1" {
		return g.checkUpdateNetNative(cfg, info)
	}
	// Fast path: one redirect-free hit to the web site (no API rate limit). The API is only
	// touched when this reports a newer tag, about once per release.
	if tag, err := latestTagFast(cfg); err == nil {
		info.Latest = strings.TrimPrefix(tag, "v")
		if !newer(tag, Version) {
			return info // no update: never call the API
		}
	}
	b, err := httpGetTimeout(cfg.APIBase+"/repos/"+cfg.Repo+"/releases/latest", 2<<20, updCheckTimeout)
	if err != nil {
		if isNetErr(err) {
			info.Error = updateNetMsg // quiet retry: the loop re-checks every minute
		} else {
			info.Error = "مقدرتش أوصل لمصدر التحديث: " + err.Error()
		}
		return info
	}
	var rel struct {
		Tag    string `json:"tag_name"`
		Body   string `json:"body"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(b, &rel); err != nil {
		info.Error = "رد مصدر التحديث مش مفهوم"
		return info
	}
	info.Latest, info.Notes = strings.TrimPrefix(rel.Tag, "v"), rel.Body
	for _, a := range rel.Assets {
		for _, n := range assetNames() {
			switch a.Name {
			case n:
				info.zipURL = a.URL
			case n + ".sha256":
				info.sumURL = a.URL
			}
		}
	}
	info.Available = newer(rel.Tag, Version) && info.zipURL != "" && info.sumURL != ""
	if newer(rel.Tag, Version) && !info.Available {
		info.Error = "النسخة الجديدة ناقصها ملف الزيب أو ملف الـ sha256"
	}
	return info
}

// updateLog appends one timestamped line to logs/update.log so the exact update
// history (every check result, every apply decision, every failure) is never a guess.
func (g *Gateway) updateLog(msg string) {
	dir := g.P.Logs()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, "update.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), msg)
	f.Close()
}

// exePathFn is the running exe path (a var so the auto-update pass can be tested end to end).
var exePathFn = os.Executable

// applyFailRetry is how long the loop waits before retrying a failed install.
// Short on purpose: most failures are transient network drops, not real blockers.
const applyFailRetry = 3 * time.Minute

// updateLoop checks for updates at start and then on the cadence the rate limiter allows,
// and installs by itself with zero clicks. It waits for primary to be closed, which only
// the process that owns the port does: a second copy of the app must never add its own
// requests to a 60-per-hour budget, or its own swap, on top of the real instance.
func (g *Gateway) updateLoop(primary <-chan struct{}) {
	<-primary
	time.Sleep(10 * time.Second)
	g.surfaceSwapFailure() // a swap that failed last run says so now, instead of staying silent
	var lastApplyFail time.Time
	for {
		info, fail := g.autoUpdatePass(lastApplyFail)
		lastApplyFail = fail
		g.refreshCatalog(g.loadUpdateCfg())
		g.dailyHousekeeping()
		// never faster than the floor, longer when the source asked us to wait
		time.Sleep(g.nextCheckDelay(info))
	}
}

// autoUpdatePass runs one zero-click update pass: check, install when newer, restart by itself.
// The banner only informs; it never requires a click. Returns the info and the failure time.
func (g *Gateway) autoUpdatePass(lastApplyFail time.Time) (UpdateInfo, time.Time) {
	if noAutoUpdate() {
		// this build was started by the swap helper to check that the new version comes up:
		// it may say an update exists, it must never start a second swap on this install
		g.updateLog("auto update skipped: this build is a swap probe")
		info := g.CheckUpdate()
		g.mu.Lock()
		g.lastUpdate = info
		g.mu.Unlock()
		return info, lastApplyFail
	}
	info := g.CheckUpdate()
	g.mu.Lock()
	g.lastUpdate = info
	g.mu.Unlock()
	if !info.Available {
		return info, lastApplyFail
	}
	switch {
	case NativeUI == "1" && g.isBadVersion(info.Latest):
		// This used to be a log line only: the check kept reporting "new version"
		// while every apply was skipped forever, with nothing on screen saying why.
		g.logCheckLine("apply skipped " + info.Latest + ": it failed to start before and was rolled back")
		g.setUpdateState("التحديث متوقف: النسخة " + info.Latest + " اتجربت قبل كده وفشلت في التشغيل فاترجعت. اضغط «جرّب النسخة دي تاني» لو عايز تحاول تاني.")
		g.mu.Lock()
		g.lastUpdate.Error = "النسخة " + info.Latest + " معلّمة إنها فشلت قبل كده، والتحديث التلقائي واقف عليها. جرّبها تاني من الزرار تحت."
		g.mu.Unlock()
	case NativeUI == "1" && g.engine().BusyForUpdate():
		g.updateLog("apply skipped " + info.Latest + ": a build is running right now")
	case NativeUI == "1" && time.Since(lastApplyFail) <= applyFailRetry:
		// quiet retry soon
	case NativeUI == "1":
		exe, err := exePathFn()
		if err != nil { // was a fully silent skip: detect-and-never-install with no trace
			g.updateLog("apply skipped " + info.Latest + ": exe path error: " + err.Error())
			g.setUpdateState("التحديث واقف: مقدرتش أحدد مسار البرنامج (" + err.Error() + ")")
			break
		}
		g.updateLog("native apply start " + info.Latest)
		g.saveState()
		if err := g.ApplyUpdateNative(info, exe); err != nil {
			lastApplyFail = time.Now()
			restartLogDir = g.P.Logs()
			restartLog("native update to " + info.Latest + " failed: " + err.Error())
			g.updateLog("apply failed " + info.Latest + ": " + err.Error())
			g.mu.Lock()
			g.lastUpdate.Error = "التحديث التلقائي فشل: " + err.Error()
			g.lastApply, g.lastApplyAt = "فشل التثبيت: "+err.Error(), time.Now()
			g.mu.Unlock()
			g.saveState()
		}
		// on success ApplyUpdateNative already spawned the swapper and exited the process
	case !g.loadUpdateCfg().Auto:
		g.updateLog("apply skipped " + info.Latest + ": auto off")
	case g.isBadVersion(info.Latest):
		g.logCheckLine("apply skipped " + info.Latest + ": it failed to start before and was rolled back")
	case g.engine().BusyForUpdate():
		g.updateLog("apply skipped " + info.Latest + ": a build is running right now")
	case time.Since(lastApplyFail) <= applyFailRetry:
		// quiet: retrying soon, no need to repeat the same line every minute
	default:
		if exe, err := exePathFn(); err == nil {
			g.updateLog("apply start " + info.Latest)
			g.saveState()
			if err := g.ApplyUpdate(info, exe); err != nil {
				lastApplyFail = time.Now()
				restartLogDir = g.P.Logs()
				restartLog("auto update to " + info.Latest + " failed: " + err.Error())
				g.updateLog("apply failed " + info.Latest + ": " + err.Error())
				g.mu.Lock()
				g.lastUpdate.Error = "التحديث التلقائي فشل: " + err.Error()
				g.lastApply, g.lastApplyAt = "فشل التثبيت: "+err.Error(), time.Now()
				g.mu.Unlock()
				g.saveState()
			} else {
				restartLogDir = g.P.Logs()
				restartLog("auto update installed " + info.Latest + ", restarting")
				g.updateLog("apply ok " + info.Latest + ", restarting")
				g.mu.Lock()
				g.lastApply, g.lastApplyAt = "اتجهزت "+info.Latest+" وبيتم التبديل — البرنامج بيقفل ويرجع يفتح", time.Now()
				g.mu.Unlock()
				g.saveState()
				restartFn(exe)
			}
		}
	}
	return info, lastApplyFail
}

// ApplyUpdate downloads, verifies and swaps the exe. exePath is the running exe. It does not restart.
func (g *Gateway) ApplyUpdate(info UpdateInfo, exePath string) error {
	if !info.Available {
		return errors.New("مفيش نسخة جديدة جاهزة")
	}
	zipPath, err := g.downloadToFile(info)
	if err != nil {
		g.updateLog("apply: download/verify failed: " + err.Error())
		return err
	}
	defer os.Remove(zipPath)
	if fi, ferr := os.Stat(zipPath); ferr == nil {
		g.updateLog(fmt.Sprintf("apply: zip ok (%d bytes, sha256 verified)", fi.Size()))
	}
	zf, err := os.Open(zipPath)
	if err != nil {
		return err
	}
	defer zf.Close()
	zfi, err := zf.Stat()
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(zf, zfi.Size())
	if err != nil {
		return errors.New("ملف التحديث تالف")
	}
	exeName := filepath.Base(exePath)
	var newExe []byte
	for _, f := range zr.File {
		entryOK := filepath.Base(f.Name) == exeName
		for _, n := range exeEntryNames() {
			if filepath.Base(f.Name) == n {
				entryOK = true
			}
		}
		if entryOK {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			newExe, err = io.ReadAll(io.LimitReader(rc, 300<<20))
			rc.Close()
			if err != nil {
				return err
			}
			break
		}
	}
	if len(newExe) < 16 {
		return errors.New("مفيش exe جوه ملف التحديث")
	}
	dir := filepath.Dir(exePath)
	tmp := filepath.Join(dir, updateTmpName(exeName))
	if err := os.WriteFile(tmp, newExe, 0o755); err != nil {
		return err
	}
	// the new binary must start and report the expected version before we replace anything
	vc := hiddenCommand(tmp, "--version")
	hideWindow(vc)
	out, err := vc.Output()
	if err != nil || !strings.Contains(string(out), info.Latest) {
		os.Remove(tmp)
		g.updateLog("apply: new exe failed the version check: " + fmt.Sprint(err))
		return errors.New("النسخة الجديدة ماقدرتش تشتغل في الفحص، التحديث اتلغى والنسخة الحالية سليمة")
	}
	prev := filepath.Join(dir, strings.TrimSuffix(exeName, filepath.Ext(exeName))+".prev"+filepath.Ext(exeName))
	os.Remove(prev)
	if err := renameRetry(exePath, prev); err != nil {
		os.Remove(tmp)
		g.updateLog("apply: could not move the running exe aside: " + err.Error())
		return err
	}
	if err := renameRetry(tmp, exePath); err != nil {
		os.Rename(prev, exePath) // put the old one back
		g.updateLog("apply: could not put the new exe in place: " + err.Error())
		return err
	}
	g.updateLog("apply: swapped exe to " + info.Latest)
	restartExpect = info.Latest
	return nil
}

// ApplyUpdateNative downloads the full native bundle zip, verifies its sha256,
// stages it next to the install dir, then hands the swap to a detached script that
// kills this process and the shell, moves the new bundle in place (keeping the old
// one as .prev for rollback), and relaunches. On success this function never
// returns: the process exits. exePath is the running backend exe
// (<install>/_internal/zaynox-backend.exe in the PyInstaller bundle).
func (g *Gateway) ApplyUpdateNative(info UpdateInfo, exePath string) error {
	// one helper per install folder: a second one copies over the same files while the
	// first is still working, which killed a real install outright
	if dir := installDirOf(exePath); dir != "" && swapHelperRunning(dir, g.now()) {
		msg := "فيه مساعد تبديل شغال على نفس المجلد دلوقتي — التبديل مايبدأش قبل ما يخلص (" + swapLockPath(dir) + ")"
		g.updateLog("native apply refused: a swap helper is at work on " + dir)
		g.setUpdateState(msg)
		return errors.New(msg)
	}
	g.setUpdateState("بينزّل النسخة الجديدة " + info.Latest + "…")
	zipPath, err := g.downloadToFile(info)
	if err != nil {
		g.setUpdateState("فشل التنزيل: " + err.Error())
		return err
	}
	defer os.Remove(zipPath)
	if fi, ferr := os.Stat(zipPath); ferr == nil {
		g.updateLog(fmt.Sprintf("native apply: zip ok (%d bytes, sha256 verified)", fi.Size()))
	}
	g.setUpdateState("النسخة اتحققت (sha256)، بيتم تجهيز التثبيت…")
	script, err := stageNativeUpdateFile(zipPath, exePath, info.Latest)
	if err != nil {
		// keep the verified zip next to the install: a manual finish (extract +
		// rename the folder) then needs no re-download
		dir := filepath.Dir(exePath)
		if strings.EqualFold(filepath.Base(dir), "_internal") {
			dir = filepath.Dir(dir)
		}
		zp := dir + "-update.zip"
		_ = copyFileTo(zipPath, zp)
		g.setUpdateState("فشل تجهيز التثبيت: " + err.Error() + " — النسخة متنزلة ومتأكد منها في " + zp)
		return err
	}
	g.updateLog("native apply: staged, swapping and restarting")
	restartLogDir = g.P.Logs()
	restartLog("native update to " + info.Latest + " staged, swapping")
	swapSpawnLog = g.updateLog
	if err := spawnDetachedFn(script); err != nil {
		// do NOT exit: the staged bundle stays for the next attempt and the app
		// keeps running, with the reason visible in settings and update.log
		g.updateLog("native apply: " + err.Error())
		g.setUpdateState(err.Error())
		return err
	}
	g.setUpdateState("اتجهزت " + info.Latest + " وبيتم التبديل — البرنامج هيقفل لحظة ويرجع يفتح، وبعدها الشاشة هتقول النسخة الشغالة فعلًا")
	g.mu.Lock()
	g.lastApply, g.lastApplyAt = "اتجهزت "+info.Latest+" وبيتم التبديل — البرنامج بيقفل ويرجع يفتح", time.Now()
	// the helper swaps the files and restarts, so this process never sees the result:
	// record the handoff and let the build that comes back confirm it
	g.appliedVersion, g.appliedAt = info.Latest, time.Now()
	// and say it in the same words the panel shows, so the old failure line stops being
	// the last thing recorded: the install that landed is the state, the failure is history
	g.lastApply, g.lastApplyAt = "اتجهزت "+info.Latest+" الساعة "+time.Now().Format("15:04")+" وبيتم التبديل", time.Now()
	g.mu.Unlock()
	g.saveState()
	exitFn(0)
	return nil
}

// applyPayload is what the settings card reads: the last attempt, the live step, and the
// download progress in bytes so the owner sees the bar moving instead of a silent wait.
func applyPayload(la, st string, got, tot int64) map[string]string {
	m := map[string]string{"msg": la, "state": st}
	if got > 0 {
		m["dl_got"] = strconv.FormatInt(got, 10)
		if tot > 0 {
			m["dl_total"] = strconv.FormatInt(tot, 10)
			pct := got * 100 / tot
			if pct > 100 {
				pct = 100
			}
			m["dl_pct"] = strconv.Itoa(int(pct))
			m["dl"] = fmt.Sprintf("بيتنزّل %s من %s ميجا (%d%%)", mbText(got), mbText(tot), pct)
		} else {
			m["dl"] = fmt.Sprintf("بيتنزّل %s ميجا", mbText(got))
		}
	}
	return m
}

// setUpdateState makes every apply step visible: the settings page reads it from
// /api/update/check (apply.state) and it lands in update.log, so a silent
// "detected but nothing happened" update cannot happen again.
func (g *Gateway) setUpdateState(s string) {
	g.mu.Lock()
	g.updState, g.updStateAt = s, time.Now()
	g.mu.Unlock()
	g.updateLog("state: " + s)
}

// spawnDetachedFn / exitFn are vars so tests can observe without a real swap.
// The swap helper MUST go through cmd.exe: a .bat is not a Win32 image, so
// hiddenCommand(script) cannot start it on Windows — that failure used to be
// swallowed and the process exited anyway, stranding the staged update.
var spawnDetachedFn = swapSpawn

// swapCmdLine is the command line that starts the swap helper.
//
// It is built by hand on purpose. Handing cmd.exe an argument like `"<script>"` makes Go
// escape the quotes the C runtime way (`\"`), which cmd.exe does not understand: it
// rejects the line and exits before running anything, so the staged update sat there with
// an untouched .bat and no log. `cmd /c ""<script>""` is the form cmd documents for a
// quoted script path, and it is passed verbatim (SysProcAttr.CmdLine), never re-escaped.
func swapCmdLine(script string) string {
	// nothing on this line but the script: a redirect here is parsed by cmd before the
	// script runs, and mixing a redirect with the handles the child already has on a file
	// is how a start that "succeeded" produced no helper at all. No pipe, no redirect.
	return `cmd /c ""` + script + `""`
}

var exitFn = os.Exit

// stageNativeUpdate extracts the bundle zip into <install>.new and writes the swap
// script <install>/Zaynox-swap.bat inside it. Returns the script path.
func stageNativeUpdate(zb []byte, exePath, latest string) (string, error) {
	return stageNativeZip(bytes.NewReader(zb), int64(len(zb)), exePath, latest)
}

// stageNativeUpdateFile stages straight from the downloaded file: the zip is read with
// ReadAt, so the whole bundle never has to be held in memory to unpack it.
func stageNativeUpdateFile(path, exePath, latest string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	return stageNativeZip(f, fi.Size(), exePath, latest)
}

func stageNativeZip(r io.ReaderAt, size int64, exePath, latest string) (string, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return "", errors.New("ملف التحديث تالف")
	}
	binDir := filepath.Dir(exePath)
	installDir := binDir
	if strings.EqualFold(filepath.Base(binDir), "_internal") {
		installDir = filepath.Dir(binDir)
	}
	staging := installDir + ".new"
	if err := os.RemoveAll(staging); err != nil { // a leftover partial stage must not mix into the new one
		return "", errors.New("مقدرتش أنضّف مجلد التجهيز القديم: " + err.Error())
	}
	// Zip entries use "/" by spec, but the workflow's Compress-Archive (Windows
	// PowerShell 5.1) writes backslashes — INCLUDING a dir entry ending in a
	// backslash (PySide6\plugins\). Go's IsDir only sees a trailing "/", so that dir used
	// to be written as an empty FILE named plugins; the next real file under it
	// then failed ENOTDIR and staging died halfway: no swap script, a broken
	// half-bundle, invisible retries forever (win-16's dead updater). Normalize
	// both separators to "/" so this behaves identically everywhere.
	norm := func(s string) string { return strings.ReplaceAll(s, `\`, "/") }
	// the zip ships one top folder (Zaynox/...); strip it so staging == bundle root
	strip := ""
	for _, f := range zr.File {
		parts := strings.SplitN(norm(f.Name), "/", 2)
		if len(parts) == 2 && parts[1] != "" {
			strip = parts[0] + "/"
			break
		}
	}
	type writtenFile struct {
		dst  string
		size int64
	}
	var written []writtenFile
	for _, f := range zr.File {
		name := strings.TrimPrefix(norm(f.Name), strip)
		if name == "" {
			continue
		}
		dst := filepath.Join(staging, filepath.FromSlash(name))
		// HasPrefix alone let ../Zaynox.new-evil/x through, and a sibling folder that
		// merely starts with the same letters: compare the real relationship.
		if rel, err := filepath.Rel(staging, dst); err != nil || rel == ".." ||
			strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return "", errors.New("ملف التحديث فيه مسار مش أمن")
		}
		if f.FileInfo().IsDir() || strings.HasSuffix(name, "/") { // dir entry, either separator style
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return "", stagingErr(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return "", stagingErr(err)
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		data, err := io.ReadAll(io.LimitReader(rc, 300<<20))
		rc.Close()
		if err != nil {
			return "", err
		}
		// a fresh DLL can lose a brief race with a virus scanner: retry before
		// giving up, and name the entry when it really fails
		var werr error
		for try := 0; try < 4; try++ {
			if werr = os.WriteFile(dst, data, 0o755); werr == nil {
				break
			}
			time.Sleep(300 * time.Millisecond)
		}
		if werr != nil {
			return "", errors.New("فشل استخراج " + name + ": " + werr.Error())
		}
		written = append(written, writtenFile{dst, int64(len(data))})
	}
	// completeness check: every file entry must be on disk with its real size —
	// a partial bundle must never reach the swap step
	missing := 0
	for _, w := range written {
		if st, err := os.Stat(w.dst); err != nil || st.Size() != w.size {
			missing++
		}
	}
	if missing > 0 {
		os.RemoveAll(staging)
		return "", errors.New("الاستخراج طلع ناقص (" + fmt.Sprint(missing) + " ملف) — التحديث اتلغى والنسخة الحالية سليمة")
	}
	// smoke check: the staged bundle must contain the backend exe we are replacing
	if _, err := os.Stat(filepath.Join(staging, filepath.Base(binDir), filepath.Base(exePath))); err != nil {
		os.RemoveAll(staging)
		return "", errors.New("النسخة الجديدة ناقصها ملف التشغيل، التحديث اتلغى")
	}
	// name the staged version: a start that finds this file knows there is a newer bundle
	// waiting and can try the swap again on its own
	_ = os.WriteFile(filepath.Join(staging, stagedVersionFile), []byte(latest), 0o644)
	// the helper replaces files one by one; it never moves the install folder
	bat, err := writeSwapScript(installDir, staging, exePath)
	if err != nil {
		return "", err
	}
	return bat, nil
}

// writeSwapScript writes the helper that puts the staged bundle in place.
//
// The old helper moved the whole install folder to .prev and moved the new one in. On a
// real machine that move fails while anything still holds a file inside the folder (the
// closing shell, a scanner, the indexer), and it retried the same move twenty times, so a
// machine that failed once failed every time and stayed on the old build forever.
//
// The helper now: runs from %TEMP% (never from the folder it touches), waits for this
// process to exit, copies the old bundle to .prev, copies the new files over the old ones
// file by file with the exe last, starts the new build, and checks it is still running 20
// seconds later. If it is not, the backup goes back and the old build starts again. Every
// step is one line in <install>-swap.log, and a failure ends with one clear line for the
// owner plus the release link.
// noAutoUpdate marks the build the swap helper starts to check that the new version comes
// up. It may look for updates and show them, but it must never start a second swap: two
// helpers on one install folder left the machine with no window and no engine at all.
func noAutoUpdate() bool { return os.Getenv("COMPANYAPP_NO_AUTOUPDATE") == "1" }

// installDirOf is the folder the bundle lives in, given the running exe (which may sit in
// _internal).
func installDirOf(exePath string) string {
	if strings.TrimSpace(exePath) == "" {
		return ""
	}
	dir := filepath.Dir(exePath)
	if strings.EqualFold(filepath.Base(dir), "_internal") {
		dir = filepath.Dir(dir)
	}
	return dir
}

// swapProbeEnv is how the new build knows the helper started it to check it, not to hand
// the swap over: with this set it skips the handoff exit at boot.
const swapProbeEnv = "ZAYNOX_SWAP_PROBE"

// swapKeptLogs are the logs the app writes inside the install folder. The copy replaces
// whatever sits there, so each one is kept next to the new file (<name>.prev.log) instead
// of being wiped: the handoff lines were lost twice that way.
var swapKeptLogs = []string{"zaynox-native.log"}

// swapKeepLogsSlot stands where the generated log-keeping lines go in the script.
const swapKeepLogsSlot = "@@keep-logs@@"

// swapCleanupSlot stands where the generated cleanup lines go in the script.
const swapCleanupSlot = "@@cleanup@@"

// swapCheckScriptPath and swapWatchScriptPath live in the temp folder, next to nothing the
// swap replaces, and the helper deletes them when it is done.
func swapCheckScriptPath() string {
	return filepath.Join(os.TempDir(), "Zaynox-swap-check.ps1")
}

func swapWatchScriptPath() string {
	return filepath.Join(os.TempDir(), "Zaynox-swap-watch.ps1")
}

// swapCheckScript compares what landed with what was staged. A hash that cannot be read is
// a difference, never a pass: the check once reported a match for a file it could not read,
// and the helper then said the swap was done over a half-replaced install.
const swapCheckScript = `# the copy is judged here: what landed against what was staged. No cmdlet is used for the
# hash, because the host that runs this script does not always have Get-FileHash, and any
# read that fails counts as a difference. The verdict is written to a result file the helper
# reads, so a check that dies or is stopped can never look like a pass.
$ErrorActionPreference = 'Continue'
trap {
    $why = $_.Exception.Message
    Write-Output ('FAIL: ' + $why)
    try { [System.IO.File]::WriteAllText($env:SWAPRESULT, 'FAIL ' + $why) } catch { }
    exit 1
}
$s = $env:SWAPS
$i = $env:SWAPI
$lock = $env:SWAPLOCK
$result = $env:SWAPRESULT
$exe = 'Zaynox.exe'
$bad = 0

function Beat {
    try { if ($lock) { [System.IO.File]::SetLastWriteTime($lock, (Get-Date)) } } catch { }
}
function Get-Sha([string]$path) {
    try {
        $fs = [System.IO.File]::Open($path, [System.IO.FileMode]::Open, [System.IO.FileAccess]::Read, [System.IO.FileShare]::ReadWrite)
        try {
            $sha = [System.Security.Cryptography.SHA256]::Create()
            $bytes = $sha.ComputeHash($fs)
            return [System.BitConverter]::ToString($bytes).Replace('-', '').ToLower()
        } finally { $fs.Close() }
    } catch { return '' }
}
function Fail([string]$why) {
    Write-Output ('FAIL: ' + $why)
    try { [System.IO.File]::WriteAllText($result, 'FAIL ' + $why) } catch { }
    exit 1
}

Beat
Write-Output ('host: ' + $PSVersionTable.PSVersion.ToString() + ' Get-FileHash: ' + [string][bool](Get-Command Get-FileHash -ErrorAction SilentlyContinue))

$a = Get-Sha (Join-Path $i $exe)
$b = Get-Sha (Join-Path $s $exe)
Write-Output ('installed exe ' + $a + ' staged exe ' + $b)
if (-not $a -or -not $b) { Fail 'the exe hash could not be read' }
if ($a -ne $b) { Fail 'the installed exe does not match the staged exe' }

$f = @(Get-ChildItem -LiteralPath $s -Recurse -File)
$n = $f.Count
if ($n -lt 1) { Fail 'the staged bundle is empty' }
for ($x = 0; $x -lt $n; $x++) {
    if (($x % 5) -eq 0) { Beat }
    $rel = $f[$x].FullName.Substring($s.Length + 1)
    $t = Join-Path $i $rel
    if (-not (Test-Path -LiteralPath $t)) {
        Write-Output ('missing in the install: ' + $rel)
        $bad++
        continue
    }
    $h1 = Get-Sha $f[$x].FullName
    $h2 = Get-Sha $t
    if (-not $h1 -or -not $h2) {
        Write-Output ('could not read the hash of ' + $rel + ', counting it as wrong')
        $bad++
        continue
    }
    if ($h1 -ne $h2) {
        $len = ''
        try { $len = (Get-Item -LiteralPath $t).Length } catch { }
        Write-Output ('different: ' + $rel + ' (staged ' + $f[$x].Length + ' bytes, install ' + $len + ' bytes)')
        $bad++
    }
}
$k = @(Get-ChildItem -LiteralPath $i -Recurse -File).Count
Write-Output ('staged files ' + $n + ', wrong in the install ' + $bad + ', files in the install ' + $k)
Beat
if ($bad -gt 0) { Fail ($bad.ToString() + ' files do not match') }
try { [System.IO.File]::WriteAllText($result, 'OK') } catch { exit 1 }
Write-Output 'the copy matches the staged bundle'
exit 0
`

// swapWatchScript is the helper's own watchdog: the helper refreshes the lock at every step,
// and a helper that stops refreshing is stopped instead of sitting silent for ever. It
// leaves on its own once the helper script is gone or no helper process is left.
const swapWatchScript = `# a helper that hangs is worse than a helper that fails, but a guard that stops a working
# helper is worse than both: it only acts after a grace period, only when the lock has been
# stale for three readings in a row, and never while the copy check is still running.
$ErrorActionPreference = 'SilentlyContinue'
$log = $env:SWAPLOG
$lock = $env:SWAPLOCK
$bat = $env:SWAPBAT
$check = $env:SWAPCHECK
if (-not $log -or -not $lock -or -not $bat) { exit 0 }
$leaf = Split-Path -Leaf $bat
$checkLeaf = ''
if ($check) { $checkLeaf = Split-Path -Leaf $check }
$limit = 180
$started = Get-Date
$stale = 0
while ($true) {
    Start-Sleep -Seconds 5
    if (-not (Test-Path -LiteralPath $bat)) { exit 0 }
    $helpers = @()
    foreach ($x in @(Get-CimInstance Win32_Process -Filter "Name='cmd.exe'")) {
        if ($x.CommandLine -like ('*' + $leaf + '*')) { $helpers += $x.ProcessId }
    }
    if ($helpers.Count -eq 0) { exit 0 }
    if ($checkLeaf) {
        $busy = $false
        foreach ($x in @(Get-CimInstance Win32_Process -Filter "Name='powershell.exe'")) {
            if ($x.CommandLine -like ('*' + $checkLeaf + '*')) { $busy = $true }
        }
        if ($busy) { $stale = 0; continue }
    }
    if ((Get-Date) -lt $started.AddSeconds($limit)) { continue }
    if (-not (Test-Path -LiteralPath $lock)) { exit 0 }
    $age = ((Get-Date) - (Get-Item -LiteralPath $lock).LastWriteTime).TotalSeconds
    if ($age -lt $limit) { $stale = 0; continue }
    $stale = $stale + 1
    if ($stale -lt 3) { continue }
    $stamp = Get-Date -Format 'yyyy-MM-dd HH:mm:ss'
    Add-Content -LiteralPath $log -Value ($stamp + ' the helper made no progress for ' + $limit + ' seconds; stopping it')
    foreach ($h in $helpers) { Stop-Process -Id $h -Force }
    exit 1
}
`

func writeSwapScript(installDir, staging, exePath string) (string, error) {
	prev := installDir + ".prev"
	shell := filepath.Join(installDir, "Zaynox.exe")
	// the helper goes inside the install folder, where the swap test looks for it
	bat := filepath.Join(installDir, "Zaynox-swap.bat")
	swapLog := swapLogPath(installDir)
	lock := swapLockPath(installDir)
	pid, ppid := fmt.Sprint(os.Getpid()), fmt.Sprint(os.Getppid())
	logq := "\"" + swapLog + "\""
	releaseURL := ""
	if r := strings.TrimSpace(DefaultRepo); r != "" {
		releaseURL = pinnedWebBase + "/" + r + "/releases/latest"
	}
	manual := "التحديث مش قادر يستبدل الملفات — اقفل البرنامج وافتحه تاني، أو نزّل النسخة من الرابط ده: " + releaseURL
	if releaseURL == "" {
		manual = "التحديث مش قادر يستبدل الملفات — اقفل البرنامج وافتحه تاني، أو نزّل النسخة من صفحة الإصدارات"
	}
	exeRel := "_internal\\zaynox-backend.exe"
	// the live log is kept before the copy, not after: once xcopy has run the file the app
	// was writing is gone, and with it the handoff lines that say what happened
	keepLogs := []string{}
	for _, name := range swapKeptLogs {
		prevName := strings.TrimSuffix(name, ".log") + ".prev.log"
		live := filepath.Join(installDir, name)
		kept := filepath.Join(installDir, prevName)
		keepLogs = append(keepLogs,
			"echo %DATE% %TIME% keeping the previous "+name+" as "+prevName+" >> "+logq,
			// an older copy of the kept log is dropped first, or the rename fails on it
			"if exist \""+kept+"\" del /q \""+kept+"\" >> "+logq+" 2>&1",
			"if exist \""+live+"\" ren \""+live+"\" \""+prevName+"\" >> "+logq+" 2>&1",
		)
	}
	// the copy is judged by the staged bundle, not by xcopy's exit code: /C keeps xcopy
	// going past a locked file and still reports success, which is how the helper said
	// "swap done" over a half-replaced install. The check is its own script with a hard
	// deadline: a hash read that never comes back must fail the swap, not hang the helper.
	stageP := strings.TrimRight(staging, `\/`)
	instP := strings.TrimRight(installDir, `\/`)
	checkPS, watchPS := swapCheckScriptPath(), swapWatchScriptPath()
	checkOut, checkErr := checkPS+".out", checkPS+".err"
	resultPS := checkPS + ".result"
	if err := os.WriteFile(checkPS, []byte(swapCheckScript), 0o644); err != nil {
		return "", errors.New("مقدرتش أكتب فحص التبديل: " + err.Error())
	}
	if err := os.WriteFile(watchPS, []byte(swapWatchScript), 0o644); err != nil {
		return "", errors.New("مقدرتش أكتب حارس التبديل: " + err.Error())
	}
	// z276: قتل مضمون للمحرك القديم + فحص نجاح بالنسخة بدل اسم العملية
	killPS, verPS := swapKillScriptPath(), swapVersionScriptPath()
	if err := os.WriteFile(killPS, []byte(swapKillScript), 0o644); err != nil {
		return "", errors.New("مقدرتش أكتب سكربت قتل المحرك القديم: " + err.Error())
	}
	if err := os.WriteFile(verPS, []byte(swapVersionScript), 0o644); err != nil {
		return "", errors.New("مقدرتش أكتب فحص نسخة التبديل: " + err.Error())
	}
	port := swapSelfPort()
	want := swapStagedVersion(staging)
	// باكدج من غير رقم نسخة (مش من عندنا، أو من نسخة قديمة) بيتجرّب زي الأول،
	// بس الحكم ساعتها: اللي بيرد لازم يقول نسخة غير اللي إحنا بنستبدلها. يعني
	// لسه بالنسخة، مش باسم عملية.
	replacing := ""
	if want == "" {
		replacing = Version
	}
	stepOut := filepath.Join(os.TempDir(), "Zaynox-swap-step.out")
	killCall := `powershell -NoProfile -ExecutionPolicy Bypass -File "` + killPS + `" > "` + stepOut + `" 2>&1`
	verCall := `powershell -NoProfile -ExecutionPolicy Bypass -File "` + verPS + `" > "` + stepOut + `" 2>&1`
	// z276b: مخرجات الخطوتين بتتنقل للوج بعد ما تخلص. الإضافة المباشرة للوج من
	// جوه PowerShell كانت بترمي IOException (الـbat ماسك الملف للإضافة)، واللوج
	// نفسه كان بيبقى ناقص سطور.
	stepFlush := "if exist \"" + stepOut + "\" type \"" + stepOut + "\" >> " + logq
	// the check runs in its own process with a deadline: past 60 seconds it is stopped and
	// counted as a failed copy, so no hash read can hold the helper hostage
	checkLine := `powershell -NoProfile -Command "$q=[char]34; ` +
		`$a1='-NoProfile -ExecutionPolicy Bypass -File '+$q+$env:SWAPCHECK+$q; ` +
		`$p=Start-Process -FilePath 'powershell.exe' -ArgumentList $a1 -PassThru -WindowStyle Hidden ` +
		`-RedirectStandardOutput $env:SWAPOUT -RedirectStandardError $env:SWAPERR; ` +
		`if (-not $p.WaitForExit(60000)) { Stop-Process -Id $p.Id -Force; ` +
		`Write-Output 'the copy check ran past 60 seconds and was stopped'; exit 1 }; exit $p.ExitCode" >> ` + logq + ` 2>&1`
	cleanup := []string{
		"del \"%SWAPCHECK%\" >> " + logq + " 2>&1",
		"del \"%SWAPWATCH%\" >> " + logq + " 2>&1",
		"del \"%SWAPOUT%\" >> " + logq + " 2>&1",
		"del \"%SWAPERR%\" >> " + logq + " 2>&1",
		"del \"%SWAPRESULT%\" >> " + logq + " 2>&1",
		"del \"" + killPS + "\" >> " + logq + " 2>&1",
		"del \"" + verPS + "\" >> " + logq + " 2>&1",
	}
	lines := []string{
		"@echo off",
		"setlocal",
		// the working directory must never be inside the folder being replaced: a shell
		// sitting in a folder keeps Windows from touching it
		"cd /d \"%TEMP%\"",
		// this line is the proof the helper ran at all
		"echo %DATE% %TIME% swap helper started >> " + logq,
		// the lock is how the app knows a helper is already at work: without it the app
		// restarts, sees the same bundle, and burns every attempt in a few seconds
		"echo " + pid + " %DATE% %TIME% > \"" + lock + "\"",
		// the helper's own watchdog: a step that hangs leaves the owner with a window that
		// never comes back and no message at all, which is worse than a swap that fails
		"set \"SWAPLOG=" + swapLog + "\"",
		"set \"SWAPLOCK=" + lock + "\"",
		"set \"SWAPBAT=%~f0\"",
		"set \"SWAPCHECK=" + checkPS + "\"",
		"set \"SWAPWATCH=" + watchPS + "\"",
		"set \"SWAPOUT=" + checkOut + "\"",
		"set \"SWAPERR=" + checkErr + "\"",
		"set \"SWAPRESULT=" + resultPS + "\"",
		"set \"SWAPS=" + stageP + "\"",
		"set \"SWAPI=" + instP + "\"",
		// z276: سكربت القتل وفحص النسخة بيقروا من دول، وبيستخدموا قبل النسخ وبعده
		"set \"SWAPKILLLOG=" + swapLog + "\"",
		"set \"SWAPKILLINSTALL=" + instP + "\"",
		"set \"SWAPKILLPORT=" + port + "\"",
		"set \"SWAPWANTPORT=" + port + "\"",
		"set \"SWAPWANTVER=" + want + "\"",
		"set \"SWAPREPLACING=" + replacing + "\"",
		"set \"SWAPDEFAULTVER=" + unstampedVersion + "\"",
		"start \"\" /b powershell -NoProfile -ExecutionPolicy Bypass -File \"%SWAPWATCH%\"",
		// the window is what the owner sees, and it is the process whose files have to be
		// released: waiting only for the engine left the helper spinning while the window
		// stayed open. The window pid is used only when it really is Zaynox.exe, so a
		// backend started from a terminal never makes the helper wait for that terminal.
		"set WINPID=" + ppid,
		// no pipe: tasklist | find hangs the helper on a real machine. PowerShell answers
		// the same question without one, and without a temporary file.
		"powershell -NoProfile -Command \"$p=Get-Process -Id %WINPID% -ErrorAction SilentlyContinue; if ($p -and $p.ProcessName -eq 'Zaynox') { exit 0 } else { exit 1 }\" 2>nul",
		"if errorlevel 1 set WINPID=0",
		"echo %DATE% %TIME% waiting for the window to exit (window pid %WINPID%, engine pid " + pid + ") >> " + logq,
		"set WAITN=0",
		":waitpid",
		// the window is the only thing worth waiting for. Waiting for the engine as well
		// hung the helper forever on a real machine: the engine stayed alive after the
		// window closed, so the swap never started.
		"if \"%WINPID%\"==\"0\" goto pidgone",
		"powershell -NoProfile -Command \"if (Get-Process -Id %WINPID% -ErrorAction SilentlyContinue) { exit 0 } else { exit 1 }\" 2>nul",
		"if errorlevel 1 goto pidgone",
		"set /a WAITN+=1",
		"if %WAITN% GEQ 60 goto windowstuck",
		// the lock is refreshed while waiting, or a slow close looks like a dead helper
		"set /a LOCKN=%WAITN% %% 10",
		"if %LOCKN%==0 echo " + pid + " %DATE% %TIME% > \"" + lock + "\"",
		"ping -n 2 127.0.0.1 >nul",
		"goto waitpid",
		// the window never closed: copying over files a running program holds is worse
		// than a failed attempt, so nothing is touched and the next try starts clean
		":windowstuck",
		// the program asked for this swap itself and its engine is already gone, so a
		// window that will not close is stopped by the helper instead of waited for. Only
		// a kill that fails is a reason to leave the files alone.
		"echo %DATE% %TIME% the window did not exit after %WAITN% seconds; stopping it (pid %WINPID%) >> " + logq,
		"taskkill /PID %WINPID% /F >> " + logq + " 2>&1",
		"echo %DATE% %TIME% window stop result: errorlevel %ERRORLEVEL% >> " + logq,
		"ping -n 6 127.0.0.1 >nul",
		"powershell -NoProfile -Command \"if (Get-Process -Id %WINPID% -ErrorAction SilentlyContinue) { exit 0 } else { exit 1 }\" 2>nul",
		"if errorlevel 1 goto pidgone",
		// the kill itself failed: copying over files a running program holds is worse
		// than a failed attempt, so nothing is touched and the next try starts clean
		":windowstuckfailed",
		"echo %DATE% %TIME% the window did not exit and could not be stopped, nothing was touched >> " + logq,
		"echo %DATE% %TIME% " + swapNeedsManualMarker + " " + manual + " >> " + logq,
		"del \"" + lock + "\" >> " + logq + " 2>&1",
		swapCleanupSlot,
		"del \"%~f0\" & exit /b 1",
		":pidgone",
		"echo %DATE% %TIME% the window is gone, waits used %WAITN% >> " + logq,
		// a process that outlives the window still holds the files: stop it here instead
		// of waiting for it, which is what never finished
		"powershell -NoProfile -Command \"if (Get-Process -Id " + pid + " -ErrorAction SilentlyContinue) { exit 0 } else { exit 1 }\" 2>nul",
		"if errorlevel 1 goto enginegone",
		"echo %DATE% %TIME% engine still running after the window closed; stopping it >> " + logq,
		"taskkill /PID " + pid + " /F >> " + logq + " 2>&1",
		":enginegone",
		"echo %DATE% %TIME% stopping anything still running from the install folder >> " + logq,
		"if \"%WINPID%\"==\"0\" goto nokillwin",
		// no /T: a tree kill here reaches the helper itself, which is how it died after
		// its first line on the Windows test
		"taskkill /PID %WINPID% /F >> " + logq + " 2>&1",
		":nokillwin",
		// no pipe, not even a PowerShell one: the helper hung on a pipe once and a step it
		// cannot finish is worse than a step written the long way
		// z276: المقارنة بقت مطبّعة (حالة الحروف، الشكل المختصر، \?\، الشرطة الأخيرة)
		// والسكربت بيرجّع 1 لو حاجة من المجلد فضلت شغالة، فالسطر في اللوج يقول إيه هي.
		killCall,
		stepFlush,
		"if errorlevel 1 echo %DATE% %TIME% WARNING: something from the install folder survived the first stop >> " + logq,
		"ping -n 2 127.0.0.1 >nul",
		"echo " + pid + " %DATE% %TIME% > \"" + lock + "\"",
		"echo %DATE% %TIME% backing up the current bundle to .prev >> " + logq,
		"if exist \"" + prev + "\" rmdir /s /q \"" + prev + "\" >> " + logq + " 2>&1",
		"robocopy \"" + installDir + "\" \"" + prev + "\" /E /R:3 /W:1 /NFL /NDL /NJH /NJS >> " + logq + " 2>&1",
		"echo " + pid + " %DATE% %TIME% > \"" + lock + "\"",
		swapKeepLogsSlot,
		"echo %DATE% %TIME% copying the new files over the old ones >> " + logq,
		"set TRIES=0",
		":copynew",
		// every attempt starts with a heartbeat: the guard reads the lock, not the clock
		"echo " + pid + " %DATE% %TIME% > \"" + lock + "\"",
		// /C keeps xcopy going past a single locked file, which a retry loop wants, but it
		// also makes xcopy's errorlevel useless: what landed is compared with what was staged
		"xcopy \"" + staging + "\\*\" \"" + installDir + "\\\" /E /Y /R /C /I >> " + logq + " 2>&1",
		"echo %DATE% %TIME% copying the version label >> " + logq,
		// z276b: الملف ده بيتنسخ بالاسم صريح، مش بالوايلدكارد: النافذة بتقرا منه
		// لما BUILD_VERSION يبقى فاضي، ونقصه معناه إن النسخة الجديدة مش معروفة.
		"if exist \"" + filepath.Join(staging, stagedVersionFile) + "\" copy /Y \"" + filepath.Join(staging, stagedVersionFile) + "\" \"" + filepath.Join(installDir, stagedVersionFile) + "\" >> " + logq + " 2>&1",
		"echo %DATE% %TIME% copying the exe last >> " + logq,
		"copy /Y \"" + filepath.Join(staging, exeRel) + "\" \"" + filepath.Join(installDir, exeRel) + "\" >> " + logq + " 2>&1",
		// the proof, not the exit code: the installed exe and every staged file must match.
		// the lock is refreshed first, so the watchdog can tell a slow check from a hung one
		"echo " + pid + " %DATE% %TIME% > \"" + lock + "\"",
		"echo %DATE% %TIME% checking the copy against the staged bundle >> " + logq,
		"if exist \"%SWAPOUT%\" del /q \"%SWAPOUT%\" >> " + logq + " 2>&1",
		"if exist \"%SWAPERR%\" del /q \"%SWAPERR%\" >> " + logq + " 2>&1",
		"if exist \"%SWAPRESULT%\" del /q \"%SWAPRESULT%\" >> " + logq + " 2>&1",
		checkLine,
		// the check's own lines go into the log, and its verdict is the result file it wrote:
		// a check that dies, is stopped or writes nothing is a failed copy, never a pass
		"if exist \"%SWAPOUT%\" type \"%SWAPOUT%\" >> " + logq + " 2>&1",
		"if exist \"%SWAPERR%\" type \"%SWAPERR%\" >> " + logq + " 2>&1",
		"set CHKRES=",
		"if exist \"%SWAPRESULT%\" set /p CHKRES=<\"%SWAPRESULT%\"",
		"if not \"%CHKRES%\"==\"OK\" goto again",
		"echo " + pid + " %DATE% %TIME% > \"" + lock + "\"",
		"echo %DATE% %TIME% the copy matches the staged bundle >> " + logq,
		// A stale engine from this folder keeps the port and answers with the old
		// version: the new window then looks up to date forever. Kill it by path
		// (never every backend on the machine), wait for the port to come free, and
		// carry on after a bounded wait with the reason in the log.
		"echo %DATE% %TIME% stopping any engine still running from this folder >> " + logq,
		"set KBE=0",
		":killbe",
		// z276: نفس سكربت القتل (مسار مطبّع + مالك البورت لو مساره جوه المجلد).
		// 0 = المجلد نضيف والبورت فاضي، 1 = لسه فيه حاجة، والسطر بيقول هي إيه.
		killCall,
		stepFlush,
		"if not errorlevel 1 goto befree",
		"set /a KBE+=1",
		"if %KBE% GEQ 3 goto bestuck",
		"ping -n 2 127.0.0.1 >nul",
		"goto killbe",
		":befree",
		"echo %DATE% %TIME% the port is free, no engine from this folder is running >> " + logq,
		"goto startnew",
		":bestuck",
		"echo %DATE% %TIME% something from this folder is still running after %KBE% tries; the version check below decides whether the swap counts >> " + logq,
		":startnew",
		// the helper's check of the new build is a plain boot, and the new build reads a
		// fresh lock plus a live helper as a handoff: it would exit at its first line and
		// the helper would put the old build back for no reason. So the lock goes first,
		// and the probe marker tells the new build it is the one being checked.
		// the lock stays through the check: it is what tells every other start that a swap is
		// still in progress, and the probe marker is what keeps the new build from reading it
		// as a handoff. It is cleared only after the check passes.
		"echo %DATE% %TIME% the copy is done, starting the new build to check it >> " + logq,
		"echo " + pid + " %DATE% %TIME% > \"" + lock + "\"",
		"set " + swapProbeEnv + "=1",
		"echo %DATE% %TIME% starting the new build on port " + port + " >> " + logq,
		// z276: نفس البورت اللي البرنامج كان شغال عليه. من غيره النافذة الجديدة
		// بترجع للافتراضي 8787 واللي بيراقب البورت القديم بيفضل يشوف المحرك القديم.
		"start \"\" \"" + shell + "\" --port " + port,
		// z276: النجاح بقى بالنسخة اللي بترد من /api/version، مش بوجود عملية اسمها Zaynox.
		// فحص 30 ثانية جوه السكربت نفسه، ولو الرد فضل قديم بنرجع للمجلد القديم.
		"echo %DATE% %TIME% checking that port " + port + " answers the staged version " + want + " >> " + logq,
		verCall,
		stepFlush,
		"if errorlevel 1 goto rollback",
		"echo %DATE% %TIME% the staged version is the one answering >> " + logq,
		// the outcome line, written before the delete so the app can read it
		"echo %DATE% %TIME% " + swapDoneMarker + " >> " + logq,
		"del \"" + lock + "\" >> " + logq + " 2>&1",
		swapCleanupSlot,
		"del \"%~f0\" & exit /b 0",
		":again",
		"set /a TRIES+=1",
		"echo " + pid + " %DATE% %TIME% > \"" + lock + "\"",
		"echo %DATE% %TIME% copy attempt %TRIES% did not match the staged bundle, errorlevel %ERRORLEVEL% >> " + logq,
		"if %TRIES% GEQ 6 goto failed",
		"ping -n 3 127.0.0.1 >nul",
		"goto copynew",
		":rollback",
		// the lock is written here and only here: the restore must never look like a free
		// moment, and it is cleared again before the old build starts, or the old build
		// would read a fresh lock as a handoff and exit too
		"echo " + pid + " %DATE% %TIME% > \"" + lock + "\"",
		"set " + swapProbeEnv + "=",
		"echo %DATE% %TIME% the new build did not stay up, putting the backup back >> " + logq,
		"goto restoreprev",
		":failed",
		// same rule as the rollback: the build that comes back must not find a fresh lock
		"set " + swapProbeEnv + "=",
		"echo %DATE% %TIME% swap failed after %TRIES% tries >> " + logq,
		"echo %DATE% %TIME% putting the backup back after a failed copy >> " + logq,
		"goto restoreprev",
		// one restore for every give-up path, and it is checked before anything is claimed:
		// a copy that stopped half way used to leave the new files in place while the log
		// said the old build was running, so the owner sat on a version that was not there
		":restoreprev",
		"echo %DATE% %TIME% restoring the backup from " + prev + " >> " + logq,
		"if not exist \"" + prev + "\" goto restorebad",
		"robocopy \"" + prev + "\" \"" + installDir + "\" /E /R:3 /W:1 /NFL /NDL /NJH /NJS >> " + logq + " 2>&1",
		// the version label follows the backup: put back when .prev has it, dropped when it
		// does not, so the install never claims a version its files do not hold
		"if exist \"" + filepath.Join(prev, ".zaynox-version") + "\" copy /Y \"" + filepath.Join(prev, ".zaynox-version") + "\" \"" + filepath.Join(installDir, ".zaynox-version") + "\" >> " + logq + " 2>&1",
		"if not exist \"" + filepath.Join(prev, ".zaynox-version") + "\" if exist \"" + filepath.Join(installDir, ".zaynox-version") + "\" del /q \"" + filepath.Join(installDir, ".zaynox-version") + "\" >> " + logq + " 2>&1",
		// the restore is checked against .prev with the same script, not assumed
		"set \"SWAPS=" + prev + "\"",
		"if exist \"%SWAPOUT%\" del /q \"%SWAPOUT%\" >> " + logq + " 2>&1",
		"if exist \"%SWAPERR%\" del /q \"%SWAPERR%\" >> " + logq + " 2>&1",
		"if exist \"%SWAPRESULT%\" del /q \"%SWAPRESULT%\" >> " + logq + " 2>&1",
		checkLine,
		"if exist \"%SWAPOUT%\" type \"%SWAPOUT%\" >> " + logq + " 2>&1",
		"if exist \"%SWAPERR%\" type \"%SWAPERR%\" >> " + logq + " 2>&1",
		"set RESTRES=",
		"if exist \"%SWAPRESULT%\" set /p RESTRES=<\"%SWAPRESULT%\"",
		"if not \"%RESTRES%\"==\"OK\" goto restorebad",
		"echo %DATE% %TIME% the backup is back in place, checked against .prev >> " + logq,
		"del \"" + lock + "\" >> " + logq + " 2>&1",
		"if exist \"" + shell + "\" start \"\" \"" + shell + "\" --port " + port,
		"echo %DATE% %TIME% the old build is running again >> " + logq,
		"goto giveup",
		// the restore itself failed: say what is true, and where the backup is
		":restorebad",
		"echo %DATE% %TIME% the copy did not complete and the old build could not be restored; the backup is at " + prev + " >> " + logq,
		":giveup",
		"echo %DATE% %TIME% swap gave up >> " + logq,
		// one line for the owner: no steps to follow, no log to read
		"echo %DATE% %TIME% " + swapNeedsManualMarker + " " + manual + " >> " + logq,
		"del \"" + lock + "\" >> " + logq + " 2>&1",
		swapCleanupSlot,
		"del \"%~f0\" & exit /b 0",
	}
	content := []byte(strings.Join(expandSwapSlots(lines, map[string][]string{
		swapKeepLogsSlot: keepLogs,
		swapCleanupSlot:  cleanup,
	}), "\r\n"))
	if err := os.WriteFile(bat, content, 0o755); err != nil {
		// some machines block .bat creation next to the install; TEMP usually works
		alt := filepath.Join(os.TempDir(), "Zaynox-swap.bat")
		if err2 := os.WriteFile(alt, content, 0o755); err2 != nil {
			return "", errors.New("مقدرتش أكتب مساعد التبديل: " + err.Error())
		}
		bat = alt
	}
	return bat, nil
}

// expandSwapSlots puts the generated lines where their slot sits, so the script stays one
// readable list instead of a hand-assembled sequence.
func expandSwapSlots(lines []string, slots map[string][]string) []string {
	out := make([]string, 0, len(lines)+8)
	for _, l := range lines {
		if gen, ok := slots[l]; ok {
			out = append(out, gen...)
			continue
		}
		out = append(out, l)
	}
	return out
}

func stagingErr(err error) error {
	switch {
	case isPermErr(err):
		return errors.New("مقدرتش أكتب في مجلد البرنامج (صلاحيات ويندوز أو antivirus بيمنع): " + err.Error() + " — النسخة الحالية شغالة زي ما هي")
	case isDiskFull(err):
		return errors.New("مفيش مساحة كفاية على القرص: " + err.Error() + " — النسخة الحالية شغالة زي ما هي")
	default:
		return errors.New("مقدرتش أجهّز مجلد التثبيت: " + err.Error() + " — النسخة الحالية شغالة زي ما هي")
	}
}

// isPermErr is a permission problem on either platform. errors.Is is enough here: Go maps
// Windows ERROR_ACCESS_DENIED onto os.ErrPermission, so the same check works everywhere.
func isPermErr(err error) bool {
	return errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM)
}

// isDiskFull is a full disk on either platform. Windows reports ERROR_DISK_FULL (112) and
// ERROR_HANDLE_DISK_FULL (39), which Go does not map onto ENOSPC, so the numbers are
// checked too. Those two numbers only mean "disk full" on Windows, so they are gated.
func isDiskFull(err error) bool {
	if errors.Is(err, syscall.ENOSPC) {
		return true
	}
	if runtime.GOOS == "windows" {
		var errno syscall.Errno
		if errors.As(err, &errno) && (int(errno) == 112 || int(errno) == 39) {
			return true
		}
	}
	return false
}

// downloadVerifiedZip fetches the update zip and checks it against the .sha256 asset.
func downloadVerifiedZip(info UpdateInfo) ([]byte, error) {
	path, err := downloadToFile(info, nil)
	if err != nil {
		return nil, err
	}
	defer os.Remove(path)
	return os.ReadFile(path)
}

// renameRetry renames with retries: on Windows an antivirus or the search indexer can
// hold the exe open for a moment, and a single attempt fails spuriously.
func renameRetry(from, to string) error {
	var err error
	for i := 0; i < 8; i++ {
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		time.Sleep(400 * time.Millisecond)
	}
	return err
}

// Rollback swaps the previous exe back.
func RollbackExe(exePath string) error {
	dir, exeName := filepath.Dir(exePath), filepath.Base(exePath)
	prev := filepath.Join(dir, strings.TrimSuffix(exeName, filepath.Ext(exeName))+".prev"+filepath.Ext(exeName))
	if _, err := os.Stat(prev); err != nil {
		return errors.New("مفيش نسخة قديمة محفوظة")
	}
	bad := exePath + ".bad"
	os.Remove(bad)
	if err := os.Rename(exePath, bad); err != nil {
		return err
	}
	if err := os.Rename(prev, exePath); err != nil {
		os.Rename(bad, exePath)
		return err
	}
	return nil
}

// listenAddr is the address the UI and tools reach us on; set once in main.
var listenAddr = "127.0.0.1:8787"
var restartLogDir string

func restartLog(msg string) {
	if restartLogDir == "" {
		return
	}
	os.MkdirAll(restartLogDir, 0o755)
	f, err := os.OpenFile(filepath.Join(restartLogDir, "restart.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err == nil {
		fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), msg)
		f.Close()
	}
}

// restartFn starts the new exe detached (it waits for our port to free up), and only exits if it really started.
var restartFn = func(exePath string) {
	cmd := hiddenCommand(exePath)
	cmd.Dir = filepath.Dir(exePath)
	cmd.Env = append(os.Environ(), "COMPANYAPP_NOBROWSER=1", "COMPANYAPP_RESTARTED=1")
	detach(cmd)
	if err := cmd.Start(); err != nil {
		restartLog("restart FAILED to start " + exePath + ": " + err.Error())
		return // stay alive on the old process so the program does not vanish
	}
	restartLog("restart: started new process pid " + fmt.Sprint(cmd.Process.Pid))
	cmd.Process.Release()
	spawnWatcher(exePath)
	time.Sleep(500 * time.Millisecond)
	os.Exit(0)
}

func (g *Gateway) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" { // settings: repo and auto
		var in struct {
			Repo string `json:"repo"`
			Auto bool   `json:"auto"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
			writeErr(w, 400, "بيانات غلط")
			return
		}
		c := g.loadUpdateCfg()
		if in.Repo != "" {
			if !repoRe.MatchString(in.Repo) {
				writeErr(w, 400, "الاسم لازم يبقى بالشكل owner/repo")
				return
			}
			// The update source is part of the build, not a setting: pointing the
			// updater at another repo would let anyone who can reach this page ship
			// their own binary as an update.
			if in.Repo != c.Repo {
				writeErr(w, 400, "مصدر التحديث مثبت ("+c.Repo+") ومش بيتغير من الواجهة. التغيير بيتم في البناء بس.")
				return
			}
			c.Repo = in.Repo
		}
		c.Auto, c.AutoSet = in.Auto, true
		g.saveUpdateCfg(c)
	}
	// a page view reads the cache; only a saved setting forces a network check, so opening
	// the panel (or the UI polling it) can never burn the update source's hourly budget
	info := g.checkUpdate(r.Method == "POST")
	cfg := g.loadUpdateCfg()
	g.mu.Lock()
	la, laAt := g.lastApply, g.lastApplyAt
	st, stAt := g.updState, g.updStateAt
	g.mu.Unlock()
	g.mu.Lock()
	got, tot := g.dlGot, g.dlTotal
	g.mu.Unlock()
	apply := applyPayload(la, st, got, tot)
	if !laAt.IsZero() {
		apply["at"] = laAt.Format("15:04:05")
	}
	if !stAt.IsZero() {
		apply["state_at"] = stAt.Format("15:04:05")
	}
	jsonOut(w, map[string]any{"info": info, "auto": cfg.Auto, "apply": apply})
}

// handleUpdateInterval saves the owner's check cadence. The feed path runs at this cadence;
// the API fallback keeps its 15-minute floor whatever is chosen here, because the API is
// what has a quota. A separate endpoint on purpose: changing the interval must not look
// like a settings save that forces a check, and it must never reset the auto flag.
func (g *Gateway) handleUpdateInterval(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	var in struct {
		Minutes int `json:"minutes"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in) != nil {
		writeErr(w, 400, "بيانات غلط")
		return
	}
	switch in.Minutes {
	case 5, 15, 30, 60:
	default:
		// zero is not a cadence: it would mean "check constantly", which the owner never
		// asked for and the page then showed as "0 دقايق". Refuse it by name.
		if in.Minutes <= 0 {
			writeErr(w, 400, "الفاصل لازم يكون أكبر من صفر — اختار ٥ أو ١٥ أو ٣٠ أو ٦٠ دقيقة")
			return
		}
		writeErr(w, 400, "الفاصل لازم يبقى ٥ أو ١٥ أو ٣٠ أو ٦٠ دقيقة")
		return
	}
	cfg := g.loadUpdateCfg()
	cfg.CheckEveryMinutes = in.Minutes
	if err := g.saveUpdateCfg(cfg); err != nil {
		writeErr(w, 500, "مقدرتش أحفظ الفاصل")
		return
	}
	g.updateLog("check interval set to " + strconv.Itoa(in.Minutes) + " minutes")
	jsonOut(w, map[string]any{"ok": "الفاصل بقى " + strconv.Itoa(in.Minutes) + " دقيقة", "minutes": in.Minutes})
}

func (g *Gateway) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	if noAutoUpdate() {
		writeErr(w, 409, "النسخة دي شغالة تحت فحص التبديل، مش هتحدّث نفسها — استنى الفحص يخلص وافتح البرنامج عادي")
		return
	}
	exe, err := os.Executable()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	g.mu.Lock()
	info := g.lastUpdate
	g.mu.Unlock()
	if !info.Available {
		info = g.checkUpdate(true)
	}
	if !info.Available {
		writeErr(w, 404, "مفيش نسخة جديدة متاحة دلوقتي")
		return
	}
	if NativeUI == "1" {
		// native bundle: download + verify + stage + swap in the background; the
		// settings page follows apply.state from /api/update/check.
		go func() {
			g.updateLog("manual native apply start " + info.Latest)
			g.saveState()
			if err := g.ApplyUpdateNative(info, exe); err != nil {
				restartLogDir = g.P.Logs()
				restartLog("manual native update to " + info.Latest + " failed: " + err.Error())
				g.mu.Lock()
				g.lastApply, g.lastApplyAt = "فشل التثبيت: "+err.Error(), time.Now()
				g.mu.Unlock()
				g.saveState()
			}
		}()
		jsonOut(w, map[string]string{"ok": "بدأ تنزيل وتثبيت " + info.Latest + " — الحالة بتظهر هنا أول بأول"})
		return
	}
	g.saveState()
	if err := g.ApplyUpdate(info, exe); err != nil {
		g.updateLog("manual apply failed " + info.Latest + ": " + err.Error())
		writeErr(w, 500, err.Error())
		return
	}
	g.updateLog("manual apply ok " + info.Latest + ", restarting")
	jsonOut(w, map[string]string{"ok": "اتحدّث لنسخة " + info.Latest + ". البرنامج بيعيد تشغيل نفسه ثواني."})
	go func() { time.Sleep(800 * time.Millisecond); restartFn(exe) }()
}

func (g *Gateway) handleUpdateRollback(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	exe, _ := os.Executable()
	restartExpect = "" // a rollback needs no watcher
	if err := RollbackExe(exe); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	jsonOut(w, map[string]string{"ok": "رجعنا للنسخة القديمة. البرنامج بيعيد تشغيل نفسه."})
	go func() { time.Sleep(800 * time.Millisecond); restartFn(exe) }()
}

var _ = url.Parse

// handleUpdateRetry clears the "this version failed to start" mark so the
// auto-updater stops skipping it, then runs one pass immediately. Without this,
// a single bad start froze updates for good with only a log line explaining it.
func (g *Gateway) handleUpdateRetry(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	p := badVersionPath(g.P.Data())
	cleared := ""
	if b, err := os.ReadFile(p); err == nil {
		cleared = strings.TrimSpace(string(b))
		os.Remove(p)
	}
	g.mu.Lock()
	g.lastUpdate.Error = ""
	g.mu.Unlock()
	g.setUpdateState("اتشالت العلامة عن النسخة " + cleared + "، بيفحص ويحاول تاني دلوقتي…")
	info, _ := g.autoUpdatePass(time.Time{})
	jsonOut(w, map[string]any{"ok": true, "cleared": cleared, "available": info.Available, "latest": info.Latest})
}

// handleUpdateSelfTest proves the update path on the owner's own machine without
// touching the running build: it asks GitHub for the newest release, downloads the
// real asset, verifies its sha256 and stages it in the update temp directory, then
// stops before any swap. Every step comes back with the real numbers so the
// settings page can show them.
func (g *Gateway) handleUpdateSelfTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	type step struct {
		Name string `json:"name"`
		OK   bool   `json:"ok"`
		Note string `json:"note"`
	}
	var steps []step
	info := g.CheckUpdate()
	if !info.Available {
		// When the check knows WHY there is nothing to install (a newer release with
		// no asset for this platform, a network failure, a missing .sha256), that
		// reason IS the answer: never replace it with "no newer version".
		note := info.Error
		if note == "" {
			note = "مفيش نسخة أحدث من اللي عندك"
			if info.Latest != "" {
				note += " (الأحدث: " + info.Latest + ")"
			}
		}
		steps = append(steps, step{"فحص GitHub", false, note})
		jsonOut(w, map[string]any{"ok": false, "steps": steps, "current": Version, "latest": info.Latest})
		return
	}
	steps = append(steps, step{"فحص GitHub", true, "لقى نسخة " + info.Latest + " (عندك " + Version + ")"})
	zipPath, err := g.downloadToFile(info)
	if err != nil {
		steps = append(steps, step{"تنزيل الأصل والتحقق من sha256", false, err.Error()})
		jsonOut(w, map[string]any{"ok": false, "steps": steps, "current": Version, "latest": info.Latest})
		return
	}
	defer os.Remove(zipPath)
	sum, _ := fileSHA(zipPath)
	zsize := int64(0)
	if fi, ferr := os.Stat(zipPath); ferr == nil {
		zsize = fi.Size()
	}
	steps = append(steps, step{"تنزيل الأصل والتحقق من sha256", true,
		fmt.Sprintf("اتنزل %d بايت، البصمة %s… وطابقت المعلن", zsize, firstN(sum, 16))})
	exe, exErr := exePathFn()
	if exErr != nil {
		steps = append(steps, step{"تجهيز النسخة في مجلد التحديث", false, "مقدرتش أحدد مسار البرنامج: " + exErr.Error()})
		jsonOut(w, map[string]any{"ok": false, "steps": steps, "current": Version, "latest": info.Latest})
		return
	}
	script, stErr := stageNativeUpdateFile(zipPath, exe, info.Latest)
	if stErr != nil {
		steps = append(steps, step{"تجهيز النسخة في مجلد التحديث", false, stErr.Error()})
		jsonOut(w, map[string]any{"ok": false, "steps": steps, "current": Version, "latest": info.Latest})
		return
	}
	steps = append(steps, step{"تجهيز النسخة في مجلد التحديث", true, "اتجهزت في " + filepath.Dir(script)})
	steps = append(steps, step{"التبديل", false, "متوقف بالسؤال ده: الفحص بيسيب النسخة مجهزة ومابيبدلش حاجة. البرنامج الحالي زي ما هو."})
	jsonOut(w, map[string]any{"ok": true, "steps": steps, "current": Version, "latest": info.Latest, "bytes": zsize})
}

// updateTmpName is the staging name for the downloaded exe. The version check starts
// it as a program, and Windows decides what may start by the extension: a name that
// ends in ".new" cannot be launched, so there the ".exe" stays last (App.new.exe).
func updateTmpName(exeName string) string {
	ext := filepath.Ext(exeName)
	if strings.EqualFold(ext, ".exe") {
		return strings.TrimSuffix(exeName, ext) + ".new" + ext
	}
	return exeName + ".new"
}

// swapDoneMarker is the line the swap helper writes last when the swap really finished.
// The helper then deletes itself, so cmd ends with a non-zero status ("The batch file
// cannot be found"); that status is never read as a failure anywhere in the app.
const swapDoneMarker = "swap done, the new build is in place"

// stagedVersionFile sits inside <install>.new and names the version it holds, so a later
// start can tell a leftover staged bundle from an older one without unzipping anything.
const stagedVersionFile = ".zaynox-version"

// swapNeedsManualMarker marks the one line the owner sees when the helper could not
// replace the files at all: one sentence and the release link, no steps to follow.
const swapNeedsManualMarker = "NEEDS-MANUAL:"

// swapLogPath is where the swap helper records a failed attempt: next to the install
// folder, so it survives the swap and the restart.
func swapLogPath(installDir string) string { return installDir + "-swap.log" }

// swapLockPath is the file a running helper keeps next to the install. Its presence is
// what stops a restarting app from starting a second attempt while the first is at work.
func swapLockPath(installDir string) string { return installDir + "-swap.lock" }

// nativeInstallDir is the folder the native bundle lives in: <install>/_internal holds
// the backend, and everything above it is what an update replaces.
func nativeInstallDir(exe string) string {
	dir := filepath.Dir(exe)
	if strings.EqualFold(filepath.Base(dir), "_internal") {
		dir = filepath.Dir(dir)
	}
	return dir
}

// arabicSwapStep turns one helper step into the Arabic sentence the panel shows. The
// helper's log stays English on purpose: it is a step list, not a user message.
func arabicSwapStep(line string) string {
	l := strings.ToLower(line)
	for _, m := range []struct{ needle, arabic string }{
		{"swap helper started", "المساعد بدأ بس مكملش"},
		{"waiting for the window", "كان مستني البرنامج يقفل"},
		{"could not be stopped", "البرنامج ماقفلش ومقدرناش نوقفه، فملمسش أي ملف"},
		{"the window did not exit", "البرنامج ماقفلش بعد 60 ثانية، فالمساعد وقفه بنفسه وكمل"},
		{"engine still running", "البرنامج قفل والمحرك فضل شغال، فوقفه المساعد وكمل"},
		{"the app exited", "البرنامج قفل، والمساعد كمّل"},
		{"stopping anything still running", "بيوقف أي حاجة لسه شغالة من مجلد التثبيت"},
		{"the port is free", "البورت بقى حر"},
		{"still running after", "حاجة من مجلد التثبيت فضلت شغالة، فكمّل برضه"},
		{"backing up", "بيعمل نسخة احتياطية"},
		{"copying the new files", "بينسخ الملفات الجديدة"},
		{"copying the exe last", "بينسخ ملف التشغيل آخر خطوة"},
		{"copy attempt", "محاولة نسخ فشلت"},
		{"starting the new build", "بيشغّل النسخة الجديدة"},
		{"checking the new build", "بيتأكد إن النسخة الجديدة شغالة"},
		{"putting the backup back", "بيرجّع النسخة الاحتياطية"},
		{"rolled back", "رجّع النسخة القديمة"},
		{"swap failed", "التبديل فشل"},
		{"swap gave up", "التبديل وقف"},
		{"restoring the backup", "بيرجّع النسخة الاحتياطية"},
		{"the backup is back in place", "النسخة الاحتياطية رجعت في مكانها بعد ما اتأكدنا منها"},
		{"the old build is running again", "النسخة القديمة رجعت شغالة"},
		{"could not be restored", "النسخ مكملش والنسخة القديمة مقدرناش نرجّعها، والنسخة الاحتياطية لسه موجودة"},
		{"made no progress", "المساعد وقف ومابقاش بيتقدم، فوقفناه قبل ما يعلّق البرنامج"},
		{"checking the copy", "بيتحقق من النسخ"},
		{"the copy matches", "النسخ طابق الحزمة"},
		{"the copy check ran past", "التحقق من النسخ أخد وقت أطول من حده، فوقفناه"},
	} {
		if strings.Contains(l, m.needle) {
			return m.arabic
		}
	}
	return "المساعد بدأ بس مكملش"
}

// swapHelperGrace is the helper's own window (60 seconds) plus a margin. Before it, a log
// with no outcome line means "still working", not "failed": the app once told the owner the
// swap failed while the helper was still legitimately waiting.
var swapHelperGrace = 90 * time.Second

// afterFn schedules the later verdict checks; replaceable in tests.
var afterFn = time.AfterFunc

type swapVerdict int

const (
	swapStillWorking swapVerdict = iota
	swapFinished
	swapFailed
)

// swapLogVerdict reads the helper's own outcome from the last line of its log instead of
// guessing it from the clock. A log with no outcome line yet is not a failure.
func swapLogVerdict(last string) swapVerdict {
	switch {
	case strings.Contains(last, swapDoneMarker):
		return swapFinished
	case strings.Contains(last, swapNeedsManualMarker):
		return swapFailed
	case strings.Contains(last, "swap failed"), strings.Contains(last, "swap gave up"):
		return swapFailed
	}
	return swapStillWorking
}

// recheckSwapVerdict asks again in a little while, so a helper that is still working gets
// its own verdict shown when it lands. It stops by itself: six checks, then whatever the
// log says is the answer.
func (g *Gateway) recheckSwapVerdict() {
	if g.swapRechecks >= 6 {
		return
	}
	g.swapRechecks++
	afterFn(15*time.Second, func() { g.surfaceSwapFailure() })
}

// surfaceSwapFailure reports a swap that failed on a previous run. This is the case the
// owner actually hit: the app came back on the old version, the screen said a new version
// exists, nothing installed, and the only trace was a log file next to the install folder.
// Now the next start says it in the settings page and in update.log.
func (g *Gateway) surfaceSwapFailure() {
	exe, err := exePathFn()
	if err != nil {
		return
	}
	p := swapLogPath(nativeInstallDir(exe))
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	lines := strings.Split(strings.TrimRight(strings.TrimRight(string(b), "\r\n"), "\n"), "\n")
	last := ""
	if len(lines) > 0 {
		last = strings.TrimSpace(lines[len(lines)-1])
	}
	if last == "" {
		return
	}
	// The log is kept, not archived: deleting it on every start destroyed the only record
	// of where a stuck helper stopped. A small marker remembers the line already reported,
	// so the same failure is still not repeated on every start.
	marker := p + ".reported"
	if mb, err := os.ReadFile(marker); err == nil && strings.TrimSpace(string(mb)) == last {
		return
	}
	// no outcome line yet: the helper is still at work, or it died before writing one.
	// Only the second case is a failure, and only after its own window has passed.
	if swapLogVerdict(last) == swapStillWorking {
		dir := nativeInstallDir(exe)
		if swapHelperRunning(dir, g.now()) {
			g.updateLog("swap helper is still at work; no verdict yet (last step: " + last + ")")
			g.recheckSwapVerdict()
			return
		}
		if fi, err := os.Stat(p); err == nil && g.now().Sub(fi.ModTime()) < swapHelperGrace {
			g.updateLog("the swap log is " + g.now().Sub(fi.ModTime()).Round(time.Second).String() +
				" old and has no verdict yet")
			g.recheckSwapVerdict()
			return
		}
	}
	// The running build was confirmed installed on this start (reconcileInstall). An old
	// failure line in this log must not put the panel back to "the update failed".
	g.mu.Lock()
	applied := g.lastApply
	g.mu.Unlock()
	if strings.HasPrefix(applied, "اتثبت "+Version) {
		// the install landed: this log is history now
		if err := os.Rename(p, p+".1"); err != nil {
			g.updateLog("could not archive the swap log: " + err.Error())
		}
		os.Remove(marker)
		return
	}
	// A helper that finished leaves the success line as its last entry and then deletes
	// itself, which makes cmd exit non-zero. That ending is success: archive it and say
	// nothing, so a completed swap is never reported to the owner as a failed install.
	if swapLogVerdict(last) == swapFinished {
		if err := os.Rename(p, p+".1"); err != nil {
			g.updateLog("could not archive the swap log: " + err.Error())
		}
		os.Remove(marker)
		return
	}
	// the log is English (it is the helper's own step list); the panel is Arabic. A raw
	// step line reached the owner once as "Mon 12/07/2026 22:45:30.22 swap helper started"
	// so every step is translated here, and an unknown one still says something true.
	// the helper's last line can already be the one sentence the owner needs, with the
	// release link: show it as it is instead of wrapping it in a second message
	if i := strings.Index(last, swapNeedsManualMarker); i >= 0 {
		g.setUpdateState(strings.TrimSpace(strings.TrimPrefix(last[i:], swapNeedsManualMarker)))
	} else {
		g.updateLog("swap helper did not finish; last step: " + last)
		g.setUpdateState("التحديث اللي فات مكملش: " + arabicSwapStep(last) + " — النسخة الحالية شغالة، والبرنامج هيعيد المحاولة لوحده")
	}
	// the log stays where it is (the evidence of the last step is the whole point); only
	// the "already told the owner" note is written
	if err := os.WriteFile(marker, []byte(last), 0o644); err != nil {
		g.updateLog("could not record the reported swap step: " + err.Error())
	}
}
