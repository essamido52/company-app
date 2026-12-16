package app

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"time"
)

//go:embed ui/index.html
var indexHTML []byte

//go:embed ui/rafeeq.html
var rafeeqHTML []byte

//go:embed ui/chat2.html
var chat2HTML []byte

//go:embed ui/icon.png
var iconPNG []byte

// The update source allows 60 unauthenticated requests an hour, and a check every minute
// used all of them in the hour, so the app locked itself out of its own updates. The floor
// is now minutes (see updateCheckFloor in update.go) with jitter, and a rate-limit answer
// pauses checks until the source says it is fine. On an error the loop backs off longer.
const updateCheckBackoff = 20 * time.Minute

// randomToken mints the per-process token that proves an action came from the
// app's own page. It is never written to disk.
func randomToken() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}

func newGateway(root string) (*Gateway, error) {
	g := &Gateway{toolDir: filepath.Join(root, "tools"), P: Paths{Root: root}, Models: map[string][]string{}, DesignModels: map[string][]string{}, cool: map[string]time.Time{}, strikes: map[string]int{}, acc: map[string]*accState{}, probe: &probeState{}, benchSt: &benchState{}, mcp: &mcpState{}, scout: &scoutState{}, usage: map[string]int{}, paidBlocked: map[string]bool{}, modelPaid: map[string]bool{}, dropped: map[string]bool{}}
	g.ownerToken = randomToken()
	// The update source is pinned in a real build. Only a test harness that starts
	// this binary itself (and can therefore already run any code as this user) may
	// point it at a local server; a config file or a request never can.
	g.updateSrcOverride = os.Getenv("COMPANYAPP_UPDATE_SRC_OVERRIDE") == "1"
	g.loadSettings()
	g.loadSemCache()
	g.client = &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 90 * time.Second, MaxIdleConnsPerHost: 8, DialContext: offlineDial}}
	for _, d := range []string{g.P.Config(), g.P.Data(), g.P.Logs(), filepath.Join(root, "projects")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	if err := readJSON(g.P.Providers(), &g.Providers); err != nil {
		g.Providers = defaultProviders()
		if err := writeJSON(g.P.Providers(), g.Providers); err != nil {
			return nil, err
		}
	}
	hasCustom := false
	for _, p := range g.Providers {
		if p.ID == "custom" {
			hasCustom = true
		}
	}
	for i := range g.Providers {
		if g.Providers[i].ID == "custom" && g.Providers[i].LimitScope != "model" { // a gateway limits per model
			g.Providers[i].LimitScope = "model"
			writeJSON(g.P.Providers(), g.Providers)
		}
	}
	if !hasCustom { // providers added in later versions appear for existing installs
		for _, p := range defaultProviders() {
			if p.ID == "custom" {
				g.Providers = append(g.Providers, p)
				writeJSON(g.P.Providers(), g.Providers)
			}
		}
	}
	hasPoll := false
	for _, p := range g.Providers {
		if p.ID == pollProviderID {
			hasPoll = true
		}
	}
	if !hasPoll { // added in a later version: appears OFF for existing installs
		g.Providers = append(g.Providers, pollinationsDefault())
		writeJSON(g.P.Providers(), g.Providers)
	}
	var tf TierFile
	if err := readJSON(g.P.Tiers(), &tf); err != nil {
		tf = defaultTiers()
		writeJSON(g.P.Tiers(), tf)
	}
	if tf.Version < 3 { // newer default ranking rules; keep the old file as a backup
		writeJSON(g.P.Tiers()+".bak", tf)
		tf = defaultTiers()
		writeJSON(g.P.Tiers(), tf)
	}
	g.Tiers = tf.Rules
	if err := g.loadAccounts(); err != nil {
		return nil, fmt.Errorf("تحميل الحسابات: %w", err)
	}
	g.loadBench()
	g.loadModelCache()
	g.loadDesignModels()
	g.loadImport()
	g.pruneModels() // capability filter on startup: dropped categories vanish from the lists
	g.pruneLogs()
	g.loadState()
	g.loadScout()
	g.mhLoad()
	if mem, err := OpenMemory(root); err == nil {
		g.Mem = mem
		g.ownMem = mem
	}
	// z250: الـmux بيتبني مرة واحدة هنا، وHandler() بترجّعه.
	g.mux = g.buildHandler()
	return g, nil
}

type persisted struct {
	Cool           map[string]time.Time `json:"cool"`
	Strikes        map[string]int       `json:"strikes"`
	Acc            map[string]*accState `json:"acc"`
	LastProbe      time.Time            `json:"last_probe,omitempty"`
	LastUsed       string               `json:"last_used,omitempty"`
	LastUsedProv   string               `json:"last_used_prov,omitempty"`
	LastApply      string               `json:"last_apply,omitempty"`
	LastApplyAt    time.Time            `json:"last_apply_at,omitempty"`
	AppliedVersion string               `json:"applied_version,omitempty"`
	AppliedAt      time.Time            `json:"applied_at,omitempty"`
	SwapTries      int                  `json:"swap_tries,omitempty"`
	Usage          map[string]int       `json:"usage,omitempty"`
	PaidBlocked    map[string]bool      `json:"paid_blocked,omitempty"`
	Dropped        map[string]bool      `json:"dropped,omitempty"`
}

// async runs a background write and keeps it counted, so teardown can wait.
func (g *Gateway) async(f func()) {
	if g.closing.Load() {
		return
	}
	g.bg.Add(1)
	go func() {
		defer g.bg.Done()
		f()
	}()
}

// waitBackground blocks until every background write this gateway started has
// finished. Tests call it before their temp folder is removed.
func (g *Gateway) waitBackground() {
	g.closing.Store(true)
	g.bg.Wait()
}

// Close stops background writers, then closes the project store. The store is a
// sqlite pool the gateway opened itself, so the gateway is its only owner.
func (g *Gateway) Close() error {
	// project loops first: they write events and files through the store
	g.mu.Lock()
	eng := g.Eng
	g.mu.Unlock()
	if eng != nil {
		eng.StopAll()
		eng.loops.Wait()
	}
	g.waitBackground()
	var first error
	// g.Mem can have been replaced after construction (a restore, a test swapping in
	// its own store): the store newGateway opened is closed too, so no handle is left.
	for _, m := range []*Memory{g.Mem, g.ownMem} {
		if m == nil {
			continue
		}
		if err := m.Close(); err != nil && first == nil {
			first = err
		}
	}
	g.Mem, g.ownMem = nil, nil
	return first
}

// saveState writes the state file without dropping what another writer put there.
//
// It used to overwrite the file with this process's own view. A hand-off written into
// state.json by anything else while the app was running (the swap test does exactly
// that) was wiped by the next save, so the next start had nothing to act on: no attempt,
// no swap helper, no log line, and the evidence gone. Now the write is a read-modify-
// write: keys this process does not set are kept, and the hand-off keys stay on disk
// until this process has actually consumed them.
func (g *Gateway) saveState() {
	g.mu.Lock()
	p := persisted{Cool: g.cool, Strikes: g.strikes, Acc: g.acc, LastProbe: g.lastProbe, LastUsed: g.lastUsed, LastUsedProv: g.lastUsedProv, LastApply: g.lastApply, LastApplyAt: g.lastApplyAt, AppliedVersion: g.appliedVersion, AppliedAt: g.appliedAt, SwapTries: g.swapTries, Usage: g.usage, PaidBlocked: g.paidBlocked, Dropped: g.dropped}
	// z250: المارشال لازم يحصل **تحت القفل**. p فيه مراجع لنفس الخرايط (g.acc,
	// g.cool, g.strikes, g.usage)، وقراءتها بعد فك القفل بتعمل race مع markOK ومع
	// أي طلب بيحدّث نفس الخرايط — وده بيوصل لـ«concurrent map read and map write».
	mine := map[string]json.RawMessage{}
	if b, err := json.Marshal(p); err == nil {
		_ = json.Unmarshal(b, &mine)
	}
	consumed := g.handoffConsumed
	path := g.P.State()
	g.mu.Unlock()
	err := writeJSON(path, mergeStateFile(path, mine, consumed))
	if err != nil {
		g.updateLog("state write failed: " + path + ": " + err.Error())
	}
}

// mergeStateFile keeps every key the new value does not set, so a field written by
// another process (or by a later version) survives this save. Hand-off keys are dropped
// only after this process has consumed them.
func mergeStateFile(path string, mine map[string]json.RawMessage, handoffConsumed bool) map[string]json.RawMessage {
	out := mine
	if out == nil {
		out = map[string]json.RawMessage{}
	}
	var old map[string]json.RawMessage
	if readJSON(path, &old) == nil {
		for k, v := range old {
			if _, ok := out[k]; !ok {
				out[k] = v
			}
		}
	}
	if handoffConsumed {
		delete(out, "applied_version")
		delete(out, "applied_at")
	}
	return out
}

func (g *Gateway) loadState() {
	var p persisted
	if err := readJSON(g.P.State(), &p); err != nil {
		// naming the path is the difference between "nothing to do" and "read the wrong
		// file": a hand-off in another folder looks exactly like no hand-off at all
		g.updateLog("state read failed: " + g.P.State() + ": " + err.Error())
		// no hand-off to read, but a staged bundle may still be sitting on disk: the
		// retry must not depend on this file existing at all
		g.reconcileInstall()
		return
	}
	g.updateLog("state read: " + g.P.State() + " (applied=" + p.AppliedVersion + " swap_tries=" + fmt.Sprint(p.SwapTries) + ")")
	now := g.now()
	if p.PaidBlocked != nil {
		g.paidBlocked = p.PaidBlocked
	}
	if p.Dropped != nil {
		g.dropped = p.Dropped
	}
	for k, t := range p.Cool {
		if t.After(now) {
			g.cool[k] = t
		}
	}
	if p.Usage != nil {
		g.usage = p.Usage
	}
	if p.Strikes != nil {
		g.strikes = p.Strikes
	}
	for k, v := range p.Acc {
		g.acc[k] = v
	}
	g.lastProbe = p.LastProbe
	g.lastUsed, g.lastUsedProv = p.LastUsed, p.LastUsedProv
	g.lastApply, g.lastApplyAt = p.LastApply, p.LastApplyAt
	g.appliedVersion, g.appliedAt = p.AppliedVersion, p.AppliedAt
	g.swapTries = p.SwapTries
	g.reconcileInstall()
}

// reconcileInstall turns a handed-off swap into a recorded success on the build that is
// actually running. Without it the panel kept showing the failure from before the swap
// long after the install had worked, which is the same lie in the other direction.
func (g *Gateway) reconcileInstall() {
	was, at := g.appliedVersion, g.appliedAt
	g.appliedVersion, g.appliedAt = "", time.Time{}
	if was != "" {
		g.handoffConsumed = true
	}
	// A staged bundle on disk is worth a try even when this start has no hand-off
	// recorded. Before, an empty appliedVersion returned here, so a machine that lost
	// the flag (or whose swap failed before the flag was written) tried the swap exactly
	// once and then never again, with the finished bundle sitting right there.
	if was == "" {
		if ok, staged := g.retryStagedSwap(); ok {
			g.retryLine(staged)
			return
		}
		return
	}
	if was == Version {
		g.swapTries = 0
		if at.IsZero() {
			at = g.now()
		}
		g.lastApply, g.lastApplyAt = "اتثبت "+Version+" الساعة "+at.Format("15:04"), at
		g.updateLog("install confirmed: running " + Version + " (handed off at " + at.Format("15:04") + ")")
	} else if ok, staged := g.retryStagedSwap(); ok {
		// the staged bundle is still on disk and this build is older: run the helper
		// again instead of leaving the update lost until the owner does something
		g.retryLine(staged)
		return
	} else {
		// The swap was handed off but this process came up on the OLD build. Saying
		// nothing here left the panel showing "اتثبت <new>" from before the exit,
		// which is a lie: the running exe is still the old one. Say it plainly and
		// point at the swap log, so "why is it still 65" has an answer on screen.
		g.updateLog("install did not take: handed off " + was + ", running " + Version)
		g.lastApply = "فشل التبديل: لسه شغال على " + Version + " — النسخة " + was +
			" اتنزّلت واتجهزت بس ماوصلتش مكانها. السبب في " + g.swapLogHint() +
			"، والنسخة الحالية شغالة زي ما هي."
		g.lastApplyAt = g.now()
	}
	g.saveState()
}

// versionPayload is what /api/version answers. When the window tells us which build it
// is, that is what "version" reports: a window that started on the new files must never
// show the old number just because a stale engine from the previous install is still
// answering. The engine's own version always travels with it, and a mismatch is logged,
// so a held port shows up as a line instead of as "you are already up to date".
func (g *Gateway) versionPayload() map[string]string {
	out := map[string]string{"version": Version, "backend_version": Version}
	shell := strings.TrimSpace(os.Getenv("COMPANYAPP_SHELL_VERSION"))
	if shell == "" {
		return out
	}
	out["version"] = shell
	if shell != Version {
		g.updateLog("version mismatch: the window is " + shell + " and this engine is " + Version)
	}
	return out
}

// retryLine records one more attempt, then hands this process over to the helper exactly
// like the first hand-off does. The helper needs these files released before it can
// replace them: a retry that leaves the program open makes the helper wait for something
// that is never going to happen, which is how every retry failed on Windows.
func (g *Gateway) retryLine(staged string) {
	g.swapTries++
	g.lastApply = "التحديث لسه متجهّز — بيعيد التبديل دلوقتي (محاولة " + fmt.Sprint(g.swapTries) + " من 3)"
	g.lastApplyAt = g.now()
	if staged != "" {
		g.appliedVersion, g.appliedAt = staged, g.now()
	}
	g.updateLog("retrying the staged swap (attempt " + fmt.Sprint(g.swapTries) + ") — closing so the helper can replace the files")
	g.saveState()
	exitFn(0)
	// only reached when something refused to close (a test fake, or a caller that cannot
	// exit): say so and leave the attempt to the next start instead of spinning
	g.updateLog("could not close the app for the retry — the attempt is left to the next start")
}

// retryStagedSwap puts the staged bundle in place again when this build is still older
// than what was staged. A swap that failed once used to lose the update until the owner
// did something by hand; now every start tries again, up to three times, and then says so.
func (g *Gateway) retryStagedSwap() (bool, string) {
	if g.swapTries >= 3 {
		g.updateLog("retry skipped: the three attempts are used up")
		return false, ""
	}
	exe, err := exePathFn()
	if err != nil || exe == "" {
		g.updateLog("retry skipped: the running exe path is unknown")
		return false, ""
	}
	dir := filepath.Dir(exe)
	if strings.EqualFold(filepath.Base(dir), "_internal") {
		dir = filepath.Dir(dir)
	}
	// a helper already at work owns this swap: a restart that starts a second attempt
	// while the first is copying files burns the attempts and can corrupt the install
	if swapHelperRunning(dir, g.now()) {
		g.updateLog("retry skipped: a swap helper is still at work (" + swapLockPath(dir) + ")")
		return false, ""
	}
	if fi, err := os.Stat(swapLockPath(dir)); err == nil {
		// the lock is older than 90 seconds: the helper is gone. Clear the lock (or it
		// would block every later attempt) and say the step it stopped at.
		g.updateLog("swap helper went silent for " + g.now().Sub(fi.ModTime()).Round(time.Second).String() +
			"; last step: " + lastSwapStep(swapLogPath(dir)))
		os.Remove(swapLockPath(dir))
	}
	// and two attempts never sit closer than 30 seconds: the window comes back within a
	// couple of seconds of closing, which used to use up all three in six
	if !g.lastApplyAt.IsZero() && g.now().Sub(g.lastApplyAt) < 30*time.Second {
		g.updateLog("retry skipped: the last attempt was " + g.now().Sub(g.lastApplyAt).Round(time.Second).String() + " ago")
		return false, ""
	}
	staging := dir + ".new"
	// the bundle itself is the evidence: a label that is missing is not a reason to ignore
	// a complete bundle, and a bundle that is not on disk at all is named with its path so
	// "read the wrong folder" cannot look like "nothing staged"
	if fi, err := os.Stat(staging); err != nil || !fi.IsDir() {
		g.updateLog("retry skipped: no staged bundle at " + staging + ": " + fmt.Sprint(err))
		return false, ""
	}
	// a staged bundle without the running exe can never be swapped in: drop it
	// instead of starting a helper that is bound to fail
	if !stagedHasFile(staging, filepath.Base(exe)) {
		g.dropStaged(staging, "ناقص "+filepath.Base(exe))
		return false, ""
	}
	// any staged bundle that is not this build is worth another try: version labels are
	// not always semver (native-win-74, 0.12.74), so an equality check is the honest one
	// and the three-attempt cap is what stops a loop
	staged := ""
	if b, err := os.ReadFile(filepath.Join(staging, stagedVersionFile)); err == nil {
		staged = strings.TrimSpace(string(b))
	} else {
		g.updateLog("retry: the bundle has no version label (" + err.Error() + ") — trying it anyway")
	}
	if staged == Version {
		g.updateLog("retry skipped: the staged bundle is this running build (" + staged + ")")
		return false, ""
	}
	g.updateLog("retrying the staged swap: bundle " + staged + " at " + staging)
	script, err := writeSwapScript(dir, staging, exe)
	if err != nil {
		g.updateLog("retry: could not write the swap helper: " + err.Error())
		return false, ""
	}
	swapSpawnLog = g.updateLog
	if err := spawnDetachedFn(script); err != nil {
		// every start would be refused the same way: say it once, on screen and in the
		// log, and stop leaving the bundle staged to be retried on each boot
		g.updateLog("retry: " + err.Error())
		g.setUpdateState(err.Error())
		g.dropStaged(staging, err.Error())
		return false, ""
	}
	return true, staged
}

// swapHelperRunning reports whether a helper is at work right now. The lock file is
// refreshed at every long step, so a lock older than five minutes means the helper died
// and the next start is free to try again.
func swapHelperRunning(installDir string, now time.Time) bool {
	fi, err := os.Stat(swapLockPath(installDir))
	if err != nil {
		return false
	}
	return now.Sub(fi.ModTime()) < 90*time.Second
}

// lastSwapStep is the helper's final line, the only trace of where it stopped.
func lastSwapStep(logPath string) string {
	b, err := os.ReadFile(logPath)
	if err != nil {
		return "مفيش لوج"
	}
	lines := strings.Split(strings.TrimRight(string(b), "\r\n"), "\n")
	if len(lines) == 0 {
		return "اللوج فاضي"
	}
	return strings.TrimSpace(lines[len(lines)-1])
}

// dropStaged removes a staged bundle that cannot be swapped in, so every later start
// stops looking at it. The program keeps running: this never closes anything.
func (g *Gateway) dropStaged(staging, why string) {
	if err := os.RemoveAll(staging); err != nil {
		g.updateLog("staged bundle ignored (" + why + "): " + err.Error())
		return
	}
	g.updateLog("staged bundle removed (" + why + "): " + staging)
}

// stagedHasFile reports whether name sits anywhere inside the staged bundle, so a bundle
// that is missing the running exe is recognised before a helper is started for it.
func stagedHasFile(dir, name string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.EqualFold(d.Name(), name) {
			found = true
			return io.EOF
		}
		return nil
	})
	return found
}

// swapLogHint names the swap helper's log for the running install, so a failed
// hand-off points at the file that says why instead of a vague message.
func (g *Gateway) swapLogHint() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return "مجلد اللوجات (swap.log)"
	}
	dir := filepath.Dir(exe)
	if strings.EqualFold(filepath.Base(dir), "_internal") {
		dir = filepath.Dir(dir)
	}
	return swapLogPath(dir)
}

func isLocalHost(h string) bool {
	host, _, err := net.SplitHostPort(h)
	if err != nil {
		host = h
	}
	return host == "127.0.0.1" || host == "localhost" || host == "[::1]" || host == "::1"
}

// guard blocks DNS-rebinding (non-local Host) and cross-site browser requests.
// isAllowedHost is isLocalHost plus, only when the owner turns it on with
// COMPANYAPP_ALLOW_LAN=1, the private LAN ranges. Public addresses are refused
// either way, so one machine on the same network can reach Rafeeq but the
// program is never exposed to the internet by a typo.
func isAllowedHost(h string) bool {
	if isLocalHost(h) {
		return true
	}
	if os.Getenv("COMPANYAPP_ALLOW_LAN") != "1" {
		return false
	}
	host := h
	if hp, _, err := net.SplitHostPort(h); err == nil {
		host = hp
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast())
}

func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isAllowedHost(r.Host) {
			http.Error(w, "forbidden", 403)
			return
		}
		if o := r.Header.Get("Origin"); o != "" {
			if u, err := url.Parse(o); err != nil || !isAllowedHost(u.Host) {
				http.Error(w, "forbidden origin", 403)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// Handler returns the one mux this gateway built at start-up.
//
// z250: قبل كده كانت بتبني mux جديد وتعيد تسجيل كل الراوتس في **كل نداء**، والتسجيل
// بيكتب على g.apiRoutes. طلبين متوازيين = كتابة متزامنة على نفس الـslice header =
// crash عند المستخدم. الـmux بيتبني مرة واحدة في newGateway، وهنا بنرجّعه زي ما هو.
func (g *Gateway) Handler() http.Handler {
	if g.mux != nil {
		return g.mux
	}
	// مسار احتياطي للاختبارات اللي بتبني Gateway بإيدها من غير newGateway.
	return g.buildHandler()
}

func (g *Gateway) buildHandler() http.Handler {
	if Flavor == "rafeeq" {
		return g.rafeeqHandler()
	}
	mux := http.NewServeMux()
	g.regAPI(mux, "/icon.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "max-age=86400")
		w.Write(iconPNG)
	})
	// 201: الواجهة النيتف هي الواجهة. الصفحة القديمة (ui/index.html) ما بقتش بتتخدم
	// على "/"؛ اللي بيفتح المنفذ من المتصفح بيروح على صفحة المحادثة الحالية (/chat).
	// الصفحة القديمة فضلت مدمجة كمرجع تصميم، مش كصفحة بتتخدم.
	g.regAPI(mux, "/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		g.ownerTokenCookie(w)
		http.Redirect(w, r, "/chat", http.StatusFound)
	})
	g.regAPI(mux, "/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			writeErr(w, 405, "POST only")
			return
		}
		g.Proxy(w, r)
	})
	g.regAPI(mux, "/v1/models", g.handleV1Models)
	g.regAPI(mux, "/api/status", g.handleStatus)
	g.regAPI(mux, "/api/store/stats", g.handleStoreStats)
	g.regAPI(mux, "/api/store/pack", g.handleStorePack)
	g.regAPI(mux, "/api/store/list", g.handleStoreList)
	g.regAPI(mux, "/api/store/view", g.handleStoreView)
	g.regAPI(mux, "/api/store/export", g.handleStoreExport)
	g.regAPI(mux, "/api/update/log", func(w http.ResponseWriter, r *http.Request) {
		tail := func(name string) []string {
			b, err := os.ReadFile(filepath.Join(g.P.Logs(), name))
			if err != nil {
				return []string{"(الملف " + name + " لسه مش موجود)"}
			}
			lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
			if len(lines) > 40 {
				lines = lines[len(lines)-40:]
			}
			return lines
		}
		jsonOut(w, map[string]any{"update": tail("update.log"), "restart": tail("restart.log")})
	})
	g.regAPI(mux, "/api/update/check", g.handleUpdateCheck)
	g.regAPI(mux, "/api/update/apply", g.handleUpdateApply)
	g.regAPI(mux, "/api/update/rollback", g.handleUpdateRollback)
	g.regAPI(mux, "/api/update/interval", g.handleUpdateInterval)
	g.regAPI(mux, "/api/update/retry", g.handleUpdateRetry)
	g.regAPI(mux, "/api/update/selftest", g.handleUpdateSelfTest)
	g.regAPI(mux, "/api/version", func(w http.ResponseWriter, r *http.Request) { jsonOut(w, g.versionPayload()) })
	g.regAPI(mux, "/api/diag", g.handleDiag)
	g.regAPI(mux, "/api/selfcheck", g.handleSelfCheck)
	g.regAPI(mux, "/api/diagnostics/config", g.handleDiagConfig)
	g.regAPI(mux, "/api/diagnostics/send", g.handleDiagSend)
	g.registerCompany(mux)
	g.registerProbe(mux)
	g.registerSelftest(mux)
	g.registerBench(mux)
	g.registerMarketing(mux)
	g.registerDesktop(mux)
	g.registerToolkit(mux)
	g.registerInstallers(mux)
	g.registerMCP(mux)
	g.registerMCPAdd(mux)
	g.registerMktChannels(mux)
	g.registerRafeeqOwnerAPI(mux)
	g.registerOps(mux)
	g.registerOwnerAPI(mux)
	g.registerFriendsAPI(mux)
	g.registerChat2(mux)
	g.regAPI(mux, "/api/gates", g.handleGates)
	g.regAPI(mux, "/api/ledger", g.handleLedger)
	g.regAPI(mux, "/api/env", func(w http.ResponseWriter, r *http.Request) {
		// Probing spawns processes, so the page never waits for it: answer from the
		// cache straight away and refresh in the background when the cache is old.
		g.mu.Lock()
		items, at, busy := g.envCache, g.envAt, g.envBusy
		stale := items == nil || time.Since(at) > 5*time.Minute
		if stale && !busy {
			g.envBusy = true
		}
		g.mu.Unlock()
		if items == nil {
			// cold start, nobody has probed yet: do it once so the card is never
			// empty. Every call after this one is answered from the cache.
			fresh := CheckEnv()
			g.mu.Lock()
			g.envCache, g.envAt, g.envBusy = fresh, time.Now(), false
			g.mu.Unlock()
			jsonOut(w, fresh)
			return
		}
		if stale && !busy {
			go func() {
				fresh := CheckEnv()
				g.mu.Lock()
				g.envCache, g.envAt, g.envBusy = fresh, time.Now(), false
				g.mu.Unlock()
			}()
		}
		jsonOut(w, items)
	})
	g.regAPI(mux, "/api/env/action", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			writeErr(w, 405, "POST only")
			return
		}
		var b struct {
			Action string `json:"action"`
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil {
			writeErr(w, 400, "bad json")
			return
		}
		msg, err := EnvAction(b.Action)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		g.mu.Lock() // let the next /api/env read probe again instead of serving the stale cache
		g.envCache, g.envAt = nil, time.Time{}
		g.mu.Unlock()
		jsonOut(w, map[string]string{"message": msg})
	})
	g.regAPI(mux, "/api/account/add", g.handleAdd)
	g.regAPI(mux, "/api/account/check", g.handleAccountCheck)
	g.registerExtras(mux)
	g.registerProtocols(mux)
	g.registerDiscovery(mux)
	g.registerInventory(mux)
	g.registerSettings(mux)
	g.registerGatewayAuth(mux)
	g.registerRepair(mux)
	g.registerGuard(mux)
	g.registerQuota(mux)
	g.registerProjectZip(mux)
	g.registerFolderImport(mux)
	g.registerProjectRename(mux)
	g.registerLastProject(mux)
	g.registerBulkToggle(mux)
	g.registerAccountMeta(mux)
	g.registerProjectClone(mux)
	g.registerWhatsMissing(mux)
	g.registerPlanTiming(mux)
	g.registerProjectHealth(mux)
	g.registerFileSearch(mux)
	g.registerChatBranch(mux)
	g.registerPlanRetry(mux)
	g.registerTranslate(mux)
	g.registerWebhookDone(mux)
	g.registerIdeas(mux)
	g.registerBackupDrive(mux)
	g.registerRatings(mux)
	g.registerSimpleMode(mux)
	g.registerIdeaGen(mux)
	g.registerIdleImprove(mux)
	g.registerPollinations(mux)
	g.registerSection8(mux)
	g.registerAccountLimits(mux)
	g.registerForgotten(mux)
	g.registerTTS(mux)
	g.registerPortable(mux)    // 75: نسخة متنقلة للبرنامج كله
	g.registerCalibration(mux) // 5: معايرة البروتوكولات جوه البرنامج
	g.registerQuickAskOpen(mux)
	g.registerRunbook(mux)
	g.registerDesignIdeas(mux)
	g.registerPrivacyInfo(mux)
	g.registerPDFExport(mux)
	g.registerEmbeddings(mux)
	g.registerLivecheck(mux)
	g.registerModelHealth(mux)
	g.registerAccess(mux)
	g.registerDesignRefs(mux)
	g.registerNewFree(mux)
	g.registerSelfAudit(mux)
	g.registerSelfApply(mux)
	g.registerSelfGen(mux)
	g.regAPI(mux, "/api/requests", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]any{"calls": g.recentCalls(), "note": "آخر ٢٠ نداء موديل من أي مسار، بالنص الكامل للطلب والرد، مع الموديل والمزود والوقت والحالة والخطأ لو فيه. مفاتيح الحسابات مش بتتسجل"})
	})
	g.registerProviderTerms(mux)
	g.regAPI(mux, "/api/account/delete", g.handleDelete)
	g.regAPI(mux, "/api/account/toggle", g.handleToggle)
	g.regAPI(mux, "/api/provider/rotate", g.handleRotate)
	g.regAPI(mux, "/api/models/refresh", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			writeErr(w, 405, "POST only")
			return
		}
		jsonOut(w, g.RefreshModels())
	})
	g.regAPI(mux, "/api/cooldown/clear", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		g.cool = map[string]time.Time{}
		g.strikes = map[string]int{}
		for _, s := range g.acc {
			s.Invalid = false
		}
		g.mu.Unlock()
		jsonOut(w, map[string]string{"ok": "تم"})
	})
	return g.recoverHTTP(g.secure(g.clientAuth(mux)))
}

// jsonOut writes one JSON response. Every list it emits is a real array: a nil
// slice or map anywhere in the payload becomes [] or {} instead of null, so a
// first run on any system answers the same shape as a populated one (a page
// that does list.map must never meet null). Struct fields tagged omitempty keep
// encoding/json's behavior: zero values stay omitted.
func jsonOut(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(normalizeJSON(v))
}

var jsonMarshalerType = reflect.TypeOf((*json.Marshaler)(nil)).Elem()

func normalizeJSON(v any) any {
	if v == nil {
		return nil
	}
	return normalizeValue(reflect.ValueOf(v))
}

// normalizeValue walks v and turns nil slices into [] and nil maps into {}, recursively,
// so no endpoint ever answers a list with null. It mirrors encoding/json's field rules
// (json tags, omitempty, inlined anonymous fields) and never calls Interface() on a
// read-only value, so embedded unexported struct types (whose exported fields
// encoding/json promotes) work without panicking.
func normalizeValue(rv reflect.Value) any {
	if !rv.IsValid() {
		return nil
	}
	if rv.CanInterface() && rv.Type().Implements(jsonMarshalerType) {
		return rv.Interface() // time.Time and friends keep their own encoding
	}
	switch rv.Kind() {
	case reflect.Slice, reflect.Array:
		if rv.Type().Elem().Kind() == reflect.Uint8 && rv.CanInterface() {
			return rv.Interface() // []byte stays base64
		}
		if rv.Kind() == reflect.Slice && rv.IsNil() {
			return []any{}
		}
		out := make([]any, rv.Len())
		for i := 0; i < rv.Len(); i++ {
			out[i] = normalizeValue(rv.Index(i))
		}
		return out
	case reflect.Map:
		if rv.IsNil() {
			return map[string]any{}
		}
		out := make(map[string]any, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			out[fmt.Sprint(normalizeValue(iter.Key()))] = normalizeValue(iter.Value())
		}
		return out
	case reflect.Struct:
		out := make(map[string]any, rv.NumField())
		rt := rv.Type()
		for i := 0; i < rt.NumField(); i++ {
			f := rt.Field(i)
			if f.PkgPath != "" && !f.Anonymous {
				continue // unexported (embedded unexported struct types still promote their exported fields)
			}
			name := f.Name
			omitempty := false
			embedded := false
			if tag := f.Tag.Get("json"); tag != "" {
				parts := strings.Split(tag, ",")
				if parts[0] == "-" {
					continue
				}
				if parts[0] != "" {
					name = parts[0]
				}
				for _, opt := range parts[1:] {
					if opt == "omitempty" {
						omitempty = true
					}
				}
			} else if f.Anonymous {
				embedded = true // an anonymous field with no json tag inlines its fields, like encoding/json
			}
			fv := rv.Field(i)
			if omitempty && fv.IsZero() {
				continue
			}
			if embedded {
				if m, ok := normalizeValue(fv).(map[string]any); ok {
					for k, v := range m {
						out[k] = v
					}
				}
				continue
			}
			out[name] = normalizeValue(fv)
		}
		return out
	case reflect.Ptr, reflect.Interface:
		if rv.IsNil() {
			return nil
		}
		return normalizeValue(rv.Elem())
	case reflect.String:
		return rv.String()
	case reflect.Bool:
		return rv.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return rv.Uint()
	case reflect.Float32, reflect.Float64:
		return rv.Float()
	}
	if rv.CanInterface() {
		return rv.Interface()
	}
	return nil
}

func (g *Gateway) handleV1Models(w http.ResponseWriter, r *http.Request) {
	type m struct {
		ID      string `json:"id"`
		Object  string `json:"object"`
		OwnedBy string `json:"owned_by"`
	}
	out := []m{{"auto", "model", "gateway"}, {"auto-light", "model", "gateway"}}
	seen := map[string]bool{}
	for _, p := range g.Providers {
		if !p.Enabled || len(g.usableAccounts(p)) == 0 {
			continue
		}
		g.mu.Lock()
		ms := g.Models[p.ID]
		g.mu.Unlock()
		for _, id := range ms {
			if g.tierOf(id) >= 1 && !seen[id] {
				seen[id] = true
				out = append(out, m{id, "model", p.ID})
			}
		}
	}
	jsonOut(w, map[string]any{"object": "list", "data": out})
}

func mask(k string) string {
	if len(k) <= 8 {
		return "****"
	}
	return "****" + k[len(k)-4:]
}

func (g *Gateway) handleStatus(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	type accOut struct {
		ID, Provider, Label, KeyMask string
		Enabled, Invalid, Verified   bool
		LastError                    string
		Requests, Failures           int
		CooldownUntil                string
		Used                         bool
	}
	accs := []accOut{}
	for _, a := range g.Accounts {
		o := accOut{ID: a.ID, Provider: a.Provider, Label: a.Label, KeyMask: mask(a.Key), Enabled: a.Enabled, Verified: a.Verified}
		if st := g.acc[a.ID]; st != nil {
			o.Invalid, o.LastError, o.Requests, o.Failures = st.Invalid, st.LastError, st.Requests, st.Failures
		}
		if t := g.cool["acct:"+a.ID]; t.After(now) {
			o.CooldownUntil = t.Format("15:04:05")
		}
		accs = append(accs, o)
	}
	type provOut struct {
		Provider
		ModelCount, StrongCount int
		Bridge                  string `json:"bridge,omitempty"`
		UsageTotal              int    `json:"usage_total"`
		ModelsAt                string `json:"models_at,omitempty"` // when the model list was last read
		AccountCap              int    `json:"account_cap"`         // owner-recorded max accounts (0 = none recorded)
	}
	caps := g.accountLimits()
	// only count models that actually answered the last probe (when a probe has run)
	working := map[string]bool{}
	probed := false
	if g.probe != nil {
		g.probe.mu.Lock()
		for _, id := range g.probe.Working {
			working[id] = true
		}
		probed = g.probe.Started != ""
		g.probe.mu.Unlock()
	}
	var ps []provOut
	for _, p := range g.Providers {
		po := provOut{Provider: p, ModelsAt: g.modelsAt[p.ID], AccountCap: caps[p.ID]}
		switch {
		case isPuterProvider(p):
			po.Bridge = "جسر التوافق مدمج: بيشتغل تلقائي بالمسار المجاني الرسمي أول ما تضيف التوكن"
		case p.ID == "custom":
			po.Bridge = "بوابة محلية: البرنامج بيكتشفها وبيضيفها تلقائي من جهازك"
		}
		for id, n := range g.usage {
			if strings.HasPrefix(id, p.ID+"/") {
				po.UsageTotal += n
			}
		}
		for _, id := range g.Models[p.ID] {
			if probed && !working[id] {
				continue
			}
			po.ModelCount++
			t := 0
			for _, r := range g.Tiers {
				if re := compileCached(r.Match); re != nil && re.MatchString(id) {
					t = r.Tier
					break
				}
			}
			if t >= 1 && t <= 3 {
				po.StrongCount++
			}
		}
		ps = append(ps, po)
	}
	var runs []RunState
	if g.Eng != nil {
		runs = g.Eng.Snapshot()
	}
	// g.mu is already held for the whole handler (see the deferred unlock above)
	active, activeProv := g.lastUsed, g.lastUsedProv
	var workingStrong []string
	if g.probe != nil && probed {
		g.probe.mu.Lock()
		for _, m := range g.probe.Working {
			if t := g.tierOf(m); t >= 1 && t <= 3 {
				workingStrong = append(workingStrong, m)
			}
		}
		g.probe.mu.Unlock()
	}
	usageCopy := map[string]int{}
	for k, v := range g.usage {
		usageCopy[k] = v
	}
	routerKeyAt := ""
	if !g.routerKeyAt.IsZero() {
		routerKeyAt = g.routerKeyAt.Format("15:04")
	}
	jsonOut(w, map[string]any{"providers": ps, "accounts": accs, "now": now.Format("15:04:05"), "runs": runs, "need_router_key": g.needRouterKey, "need_router_key_at": routerKeyAt, "active": active, "active_prov": activeProv, "working_strong": workingStrong, "usage": usageCopy, "gateway": "http://" + listenAddr + "/v1", "gate_count": GateCount()})
}

func (g *Gateway) handleAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	var in struct {
		Provider, Label, Key string
		Extra                map[string]string
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeErr(w, 400, "بيانات غلط")
		return
	}
	in.Key = strings.TrimSpace(in.Key)
	p, ok := g.provByID(in.Provider)
	if !ok || in.Key == "" {
		writeErr(w, 400, "بيانات غلط")
		return
	}
	// one small request first: a wrong key is refused here, not discovered at the first
	// use. Nothing is saved when the provider rejects it.
	// Only a 401/403 from the provider means the key is wrong. A 400, 404, 405, 5xx or a
	// network answer means the check did not answer, which is not a reason to refuse a
	// key: the account is saved and marked "not verified".
	ids, verr := g.fetchModels(p, Account{Provider: p.ID, Key: in.Key, Extra: in.Extra})
	if verr != nil && errors.Is(verr, errKeyRejected) {
		g.logDecision("account", "رفض إضافة حساب "+p.ID, redact(verr.Error()))
		capHint := ""
		if looksLikeAccountCap(verr.Error()) {
			capHint = " (الرد بيتكلم عن حد أقصى للحسابات عند المزود: سجّل الحد من /api/provider/account-limit عشان يظهر لك تحذير)"
		}
		writeErr(w, 400, "المفتاح اترفض: "+redact(verr.Error())+". اتأكد إنه صح وإن الحساب بيشتغل، ومفيش حاجة اتسجلت"+capHint)
		return
	}
	if ids == nil {
		ids = []string{} // the read failed, but that is not a rejected key: do not read again
	}
	verified, kerr := g.verifyKey(p, Account{Provider: p.ID, Key: in.Key, Extra: in.Extra})
	if kerr != nil {
		g.logDecision("account", "رفض إضافة حساب "+p.ID, redact(kerr.Error()))
		writeErr(w, 400, redact(kerr.Error())+". اتأكد إن المفتاح صح وإن الحساب شغال، ومفيش حاجة اتسجلت")
		return
	}
	acc, msg, count, err := g.addAccount(p, in.Label, in.Key, in.Extra, ids)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if p.ID == "openrouter" {
		go g.refreshTiers(0) // read the key's own daily limit now, so the limits screen has it ready
	}
	switch {
	case verr != nil:
		msg = "اتحفظ من غير تحقق: فحص المفتاح مش قاطع (" + redact(verr.Error()) + ")، وده مش معناه إن المفتاح غلط. أول استخدام هو اللي هيبين"
	case verified:
		g.mu.Lock()
		for i := range g.Accounts {
			if g.Accounts[i].ID == acc.ID {
				g.Accounts[i].Verified = true
			}
		}
		g.saveAccounts()
		g.mu.Unlock()
		msg = "اتحفظ والمفتاح اتحقق منه ✓"
	default:
		msg = "اتحفظ من غير تحقق: مفيش endpoint معروف للمزود ده بيرفض المفتاح الغلط، فالتحقق مش ممكن دلوقتي. أول استخدام هو اللي هيبين لو المفتاح صح"
	}
	extra := ""
	if !p.RotateAccounts {
		n := 0
		for _, a := range g.Accounts {
			if a.Provider == p.ID {
				n++
			}
		}
		if n > 1 {
			extra = "ملحوظة: التبديل بين حسابات " + p.Name + " مقفول، الحساب ده مش هيتستخدم غير لما تفعله."
		}
	}
	{
		n := 0
		g.mu.Lock()
		for _, a := range g.Accounts {
			if a.Provider == p.ID {
				n++
			}
		}
		g.mu.Unlock()
		if wmsg := g.accountCapWarning(p, n); wmsg != "" {
			extra = strings.TrimSpace(extra + " " + wmsg)
		}
	}
	g.logDecision("account", "إضافة حساب "+p.ID+" ("+acc.Label+")", msg)
	jsonOut(w, map[string]any{"id": acc.ID, "message": msg, "free_models": count, "note": extra, "verified": verified})
}

// handleAccountCheck tests a key against the provider's real model list WITHOUT
// saving anything: the Models page "test" button. The key is never logged.
func (g *Gateway) handleAccountCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	var in struct {
		Provider, Label, Key string
		Extra                map[string]string
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeErr(w, 400, "بيانات غلط")
		return
	}
	in.Key = strings.TrimSpace(in.Key)
	p, ok := g.provByID(in.Provider)
	if !ok || in.Key == "" {
		writeErr(w, 400, "بيانات غلط")
		return
	}
	ids, err := g.fetchModels(p, Account{Provider: p.ID, Key: in.Key, Extra: in.Extra})
	if err != nil {
		jsonOut(w, map[string]any{"ok": false, "error": redact(err.Error())})
		return
	}
	u, _ := g.filterUseful(ids)
	jsonOut(w, map[string]any{"ok": true, "models": len(ids), "useful": len(u)})
}

// addAccount stores a provider account and validates it with a real call to its model list.
// addAccount stores a provider account and validates it with a real call to its model
// list. A caller that already read the list passes it in prefetch, so adding an account
// costs one request, not two.
func (g *Gateway) addAccount(p Provider, label, key string, extra map[string]string, prefetch ...[]string) (Account, string, int, error) {
	// z242: شكل المفتاح بيتفحص قبل أي حفظ. رسالة الرفض بتقول المتوقع ومابتعرضش المفتاح.
	if why := keyShapeProblem(p, key, extra); why != "" {
		return Account{}, why, 400, errors.New(why)
	}
	g.mu.Lock()
	n := 0
	for _, a := range g.Accounts {
		if a.Provider == p.ID {
			n++
		}
	}
	acc := Account{ID: fmt.Sprintf("%s-%d", p.ID, time.Now().UnixNano()), Provider: p.ID, Label: label, Key: key, Extra: extra, Enabled: true}
	if acc.Label == "" {
		acc.Label = fmt.Sprintf("%s #%d", p.Name, n+1)
	}
	g.Accounts = append(g.Accounts, acc)
	err := g.saveAccounts()
	g.mu.Unlock()
	if err != nil {
		return acc, "", 0, err
	}
	msg := "تمام"
	var count int
	if len(prefetch) > 0 && prefetch[0] != nil {
		u, d := g.filterUseful(prefetch[0])
		g.mu.Lock()
		if g.Models == nil {
			g.Models = map[string][]string{}
		}
		if g.DesignModels == nil {
			g.DesignModels = map[string][]string{}
		}
		g.Models[p.ID] = mergeModels(g.Models[p.ID], u)
		g.DesignModels[p.ID] = mergeModels(g.DesignModels[p.ID], d)
		writeJSON(g.P.ModelCache(), g.Models)
		writeJSON(g.designPath(), g.DesignModels)
		g.mu.Unlock()
		count = len(prefetch[0])
	} else if len(p.StaticModels) == 0 {
		ids, ferr := g.fetchModels(p, acc)
		if ferr != nil {
			msg = "اتحفظ، بس الفحص فشل: " + redact(ferr.Error())
			// a rejected key marks the account invalid right away so the Models
			// page shows it clearly instead of a dead-but-normal-looking account
			g.markFail(acc, redact(ferr.Error()), strings.Contains(ferr.Error(), "مرفوض"))
		} else {
			u, d := g.filterUseful(ids)
			g.mu.Lock()
			g.Models[p.ID] = mergeModels(g.Models[p.ID], u)
			g.DesignModels[p.ID] = mergeModels(g.DesignModels[p.ID], d)
			writeJSON(g.P.ModelCache(), g.Models)
			writeJSON(g.designPath(), g.DesignModels)
			g.mu.Unlock()
			count = len(ids)
		}
	} else {
		// A provider that lists its models in providers.json still needs them in
		// the model cache, otherwise the account looks ready and the chat says
		// "no model available". Say plainly that no connection was checked.
		g.mu.Lock()
		g.Models[p.ID] = mergeModels(g.Models[p.ID], p.StaticModels)
		g.DesignModels[p.ID] = mergeModels(g.DesignModels[p.ID], p.StaticModels)
		writeJSON(g.P.ModelCache(), g.Models)
		writeJSON(g.designPath(), g.DesignModels)
		g.mu.Unlock()
		count = len(p.StaticModels)
		msg = "اتحفظ. الموديلات من القائمة الثابتة بتاعة المزود، والاتصال نفسه لسه مش مفحوص."
	}
	return acc, msg, count, nil
}

func (g *Gateway) handleDelete(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	g.mu.Lock()
	var out []Account
	for _, a := range g.Accounts {
		if a.ID != id {
			out = append(out, a)
		}
	}
	g.Accounts = out
	err := g.saveAccounts()
	g.mu.Unlock()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	jsonOut(w, map[string]string{"ok": "اتمسح"})
}

func (g *Gateway) handleToggle(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	g.mu.Lock()
	for i := range g.Accounts {
		if g.Accounts[i].ID == id {
			g.Accounts[i].Enabled = !g.Accounts[i].Enabled
		}
	}
	err := g.saveAccounts()
	g.mu.Unlock()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	jsonOut(w, map[string]string{"ok": "تمام"})
}

func (g *Gateway) handleRotate(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	g.mu.Lock()
	for i := range g.Providers {
		if g.Providers[i].ID == id {
			g.Providers[i].RotateAccounts = !g.Providers[i].RotateAccounts
		}
	}
	err := writeJSON(g.P.Providers(), g.Providers)
	g.mu.Unlock()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	jsonOut(w, map[string]string{"ok": "تمام"})
}

// launchLog records every window-launch attempt so a browser-fallback on the
// user's machine is diagnosable from logs/launch.log instead of a guess.
var launchLogDir string

func launchLog(msg string) {
	if launchLogDir == "" {
		return
	}
	os.MkdirAll(launchLogDir, 0o755)
	if f, err := os.OpenFile(filepath.Join(launchLogDir, "launch.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), msg)
		f.Close()
	}
}

// bundledRuntime launches the runtime shipped next to the exe, so the
// installed program never depends on a browser the user has installed.
// Returns false when no bundled runtime exists (plain zip installs).
func bundledRuntime(u string) bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	dir := filepath.Dir(exe)
	var rt string
	if runtime.GOOS == "windows" {
		rt = filepath.Join(dir, "runtime", "chrome-win", "chrome.exe")
	} else if runtime.GOOS == "linux" {
		rt = filepath.Join(dir, "runtime", "chrome-linux", "chrome")
	} else {
		return false
	}
	if _, err := os.Stat(rt); err != nil {
		return false
	}
	profile := filepath.Join(dir, "data", "window")
	args := []string{"--app=" + u, "--user-data-dir=" + profile, "--no-first-run", "--no-default-browser-check", "--disable-features=Translate,TranslateUI", "--disable-session-crashed-bubble"}
	cmd := hiddenCommand(rt, args...)
	// snapshot chromium has no Google API keys: keep its infobar out of the app window
	cmd.Env = append(os.Environ(), "GOOGLE_API_KEY=no", "GOOGLE_DEFAULT_CLIENT_ID=no", "GOOGLE_DEFAULT_CLIENT_SECRET=no")
	if err := cmd.Start(); err != nil {
		launchLog("bundled runtime failed: " + err.Error())
		return false
	}
	launchLog("app window via bundled runtime")
	return true
}

// openBrowser opens the UI as its own desktop window (chrome-family --app
// mode with a dedicated profile dir: no address bar, its own taskbar icon,
// opens even when the browser is already running). Falls back to the default
// browser only when no chrome-family browser is found or starts.
func openBrowser(u string) {
	appURL := "--app=" + u
	var cands [][]string
	isWin := runtime.GOOS == "windows"
	if bundledRuntime(u) {
		return
	}
	if isWin {
		profile := filepath.Join(os.Getenv("LocalAppData"), "ZaynoxWindow")
		var paths []string
		pf, pfx, lad := os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LocalAppData")
		for _, base := range []string{pf, pfx, lad} {
			if base == "" {
				continue
			}
			// Brave first: Mo's browser. Then the rest of the chromium family.
			for _, rel := range []string{
				`BraveSoftware\Brave-Browser\Application\brave.exe`,
				`Google\Chrome\Application\chrome.exe`,
				`Microsoft\Edge\Application\msedge.exe`,
				`Vivaldi\Application\vivaldi.exe`,
				`Chromium\Application\chrome.exe`,
				`Programs\Opera\launcher.exe`,
				`Opera\launcher.exe`,
			} {
				paths = append(paths, filepath.Join(base, rel))
			}
		}
		// registry App Paths: the authoritative install location on Windows
		for _, exe := range []string{"brave.exe", "chrome.exe", "msedge.exe", "vivaldi.exe", "opera.exe", "chromium.exe"} {
			for _, hive := range []string{"HKLM", "HKCU"} {
				key := hive + `\SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\` + exe
				if out, err := hiddenCommand("reg", "query", key, "/ve").Output(); err == nil {
					for _, ln := range strings.Split(string(out), "\n") {
						ln = strings.TrimSpace(ln)
						if i := strings.Index(ln, `REG_SZ`); i >= 0 {
							paths = append(paths, strings.TrimSpace(ln[i+6:]))
						}
					}
				}
			}
		}
		seen := map[string]bool{}
		for _, p := range paths {
			if p == "" || seen[p] {
				continue
			}
			seen[p] = true
			cands = append(cands, []string{p, appURL, "--user-data-dir=" + profile, "--no-first-run", "--disable-features=Translate"})
		}
	} else if runtime.GOOS == "darwin" {
		if err := hiddenCommand("open", "-na", "Google Chrome", "--args", appURL).Start(); err == nil {
			launchLog("app window via open -na 'Google Chrome'")
			return
		}
		launchLog("chrome app mode unavailable, falling back to default browser")
		hiddenCommand("open", u).Start()
		return
	} else {
		for _, c := range []string{"brave-browser", "brave", "google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "vivaldi", "opera"} {
			cands = append(cands, []string{c, appURL})
		}
	}
	for _, c := range cands {
		p, err := exec.LookPath(c[0])
		if err != nil {
			if _, err2 := os.Stat(c[0]); err2 == nil {
				p = c[0]
			} else {
				launchLog("skip (not found): " + c[0])
				continue
			}
		}
		if err := hiddenCommand(p, c[1:]...).Start(); err == nil {
			launchLog("app window via: " + p)
			return
		} else {
			launchLog("failed to start " + p + ": " + err.Error())
		}
	}
	if isWin {
		launchLog("no chrome-family browser found, falling back to default browser (rundll32)")
		hiddenCommand("rundll32", "url.dll,FileProtocolHandler", u).Start()
		return
	}
	launchLog("no chrome-family browser found, falling back to xdg-open")
	hiddenCommand("xdg-open", u).Start()
}

// maybeMigrateExe moves an install from the pre-rebrand CompanyApp(.exe) to
// Zaynox(.exe): copy self next to the old file, relaunch, exit; the new
// process removes the leftover. One-time, invisible to the user.
func maybeMigrateExe() {
	if Flavor != "zaynox" {
		return
	}
	if os.Getenv("COMPANYAPP_HOME") != "" {
		return // test/override layouts keep the exe name they chose
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	dir, base := filepath.Dir(exe), filepath.Base(exe)
	want := "Zaynox"
	legacy := "CompanyApp"
	if runtime.GOOS == "windows" {
		want, legacy = want+".exe", legacy+".exe"
	}
	if strings.EqualFold(base, want) {
		for i := 0; i < 5; i++ { // the old process may take a moment to exit
			if err := os.Remove(filepath.Join(dir, legacy)); err == nil || os.IsNotExist(err) {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		return
	}
	if !strings.EqualFold(base, legacy) {
		return
	}
	b, err := os.ReadFile(exe)
	if err != nil {
		return
	}
	dst := filepath.Join(dir, want)
	if err := os.WriteFile(dst, b, 0o755); err != nil {
		return
	}
	cmd := hiddenCommand(dst, os.Args[1:]...)
	cmd.Stdout, cmd.Stderr, cmd.Stdin = os.Stdout, os.Stderr, os.Stdin
	cmd.Dir = dir
	cmd.Env = os.Environ()
	if err := cmd.Start(); err != nil {
		return
	}
	os.Exit(0)
}

// Flavor names the program this binary is: "zaynox" (the full program) or
// "rafeeq" (the friends' mini). Set at build time:
//
//	-ldflags "-X companyapp/app.Flavor=rafeeq"
var Flavor = "zaynox"

// appDisplayName is the user-visible brand of this binary.
func appDisplayName() string {
	if Flavor == "rafeeq" {
		return "Rafeeq"
	}
	return "Zaynox"
}

func Main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println(appDisplayName(), Version)
		return
	}
	maybeMigrateExe()
	if len(os.Args) > 1 && os.Args[1] == "--watch" {
		watchMain(os.Args[2:])
		return
	}
	exe, _ := os.Executable()
	root := filepath.Dir(exe)
	if v := os.Getenv("COMPANYAPP_HOME"); v != "" {
		root = v
	}
	port := "8787"
	if v := os.Getenv("COMPANYAPP_PORT"); v != "" {
		port = v
	}
	// z252: مجلد أدوات البرنامج بيتحدد مرة واحدة هنا، قبل أي goroutine تبدأ.
	SetToolsRoot(root)
	g, err := newGateway(root)
	if err == nil && hasArg(os.Args, "-guard") {
		// z261: نفس الخدمة بدون واجهة: نفس الملف، نفس الكود، نفس التقرير. السيرفر
		// بعدين = مكان تاني بيشغّل الأمر ده. المشاريع من ZAYNOX_GUARD_PROJECTS.
		var projects []string
		for _, p := range strings.Split(os.Getenv("ZAYNOX_GUARD_PROJECTS"), ",") {
			if p = strings.TrimSpace(p); p != "" {
				projects = append(projects, p)
			}
		}
		if len(projects) == 0 {
			fmt.Println("الحارس محتاج مشاريع في ZAYNOX_GUARD_PROJECTS (مفصولة بفاصلة). مابدأش.")
		} else if gerr := g.guard().Start(projects, GuardEvery); gerr != nil {
			fmt.Println("الحارس مابدأش:", gerr)
		} else {
			fmt.Println("الحارس بدأ يراقب", len(projects), "مشروع. التقرير في", g.guardDir())
		}
	}
	if len(os.Args) > 1 && os.Args[1] == "-selfcheck" && err == nil { // CLI self-test for support
		rep := g.RunSelfCheck()
		fmt.Printf("self-test: ناجح %d | فاشل %d | مش متختبرش %d — التقرير في %s\n", rep.Pass, rep.Fail, rep.NotTested, filepath.Join(g.P.Data(), "diagnostics", "latest.txt"))
		for _, it := range rep.Items {
			if it.Status != "pass" {
				fmt.Printf("[%s] %s: %s\n", it.Status, it.ID, it.Detail)
			}
		}
		return
	}
	if err != nil {
		fmt.Println("خطأ في التشغيل:", err)
		fmt.Println("مجلد البيانات:", root)
		if g != nil {
			restartLogDir = g.P.Logs()
			launchLogDir = g.P.Logs()
			restartLog("startup failed: " + err.Error())
		}
		fmt.Println("اضغط Enter للخروج")
		time.Sleep(10 * time.Second)
		os.Exit(1)
	}
	// 175: كل شغل خلفي بيمسك نفسه. panic في أي واحد منهم مكانش يقتل البرنامج،
	// دلوقتي بيتكتب في data/crash.log والعملية تكمل وترد على الواجهة.
	g.safeGo("save-state", "", func() {
		for range time.Tick(15 * time.Second) {
			g.saveState()
		}
	})
	g.safeGo("auto-setup", "", g.autoSetup)   // zero-click onboarding: detect the local gateway, probe, benchmark
	g.safeGo("mcp-refresh", "", g.mcpRefresh) // discover MCP add-ons already on the machine
	g.safeGo("scout", "", g.scoutLoop)        // continuous discovery: new free models and vetted remote add-ons
	instanceReady := make(chan struct{})      // closed once this process owns the port
	g.safeGo("update-loop", "", func() { g.updateLoop(instanceReady) })
	g.safeGo("pack-old", "", func() {
		for {
			g.PackOld(24 * time.Hour)
			time.Sleep(6 * time.Hour)
		}
	})
	g.safeGo("cleanup", "", g.cleanupLoop)
	g.safeGo("model-health", "", g.mhLoop) // A24: read every provider's own model list once a day, read-only
	// A run that was live when the process died continues by itself: nobody has to press
	// Start. A stopped or blocked run is left alone.
	g.notePreviousLife()                           // a previous process that died leaves a time and a point
	stopBeat := g.startHeartbeat(10 * time.Second) // 175: نبضة كل ١٠ ثواني فيها الـpid والحالة
	defer stopBeat()
	g.safeGo("resume", "", func() {
		time.Sleep(2 * time.Second)
		g.engine().ResumePending()
	})
	g.safeGo("idle", "", g.idleLoop)
	addr := "127.0.0.1:" + port
	listenAddr = addr
	ln, err := net.Listen("tcp", addr)
	if err != nil && os.Getenv("COMPANYAPP_RESTARTED") != "" { // we were started by an update: wait for the old process to free the port
		restartLogDir = g.P.Logs()
		launchLogDir = g.P.Logs()
		for i := 0; i < 60 && err != nil; i++ {
			time.Sleep(500 * time.Millisecond)
			ln, err = net.Listen("tcp", addr)
		}
		if err != nil {
			restartLog("new process could not take port " + port + ": " + err.Error())
		}
	}
	if err != nil {
		if os.Getenv("COMPANYAPP_RESTARTED") != "" { // an update restart that never got the port back
			restartLog("port never freed after restart " + port)
		}
		// a second double-click while the app is already running: just open the
		// window on the live instance and leave quietly. Zero clicks, no errors.
		// headless launches (COMPANYAPP_NOBROWSER, e.g. the native shell) never open a window.
		if os.Getenv("COMPANYAPP_NOBROWSER") == "" {
			fmt.Println("البرنامج شغال بالفعل، بفتح النافذة.")
			openDesktop("http://" + addr)
		}
		return
	}
	close(instanceReady) // we own the port: from here this process is the one that updates
	restartLogDir = g.P.Logs()
	launchLogDir = g.P.Logs()
	// background mode was switched on by the owner before: bring the tray icon back
	if scTrayLoad(g).Enabled {
		if err := trayStart(func() { openDesktop("http://" + addr) }, func() { openDesktop("http://" + addr + "/?quick=1") }); err != nil && err.Error() != "" {
			launchLog("tray: " + err.Error())
		}
	}
	if os.Getenv("COMPANYAPP_RESTARTED") != "" {
		restartLog("new process " + Version + " is up")
	}
	fmt.Println("البرنامج شغال على http://" + addr)
	if os.Getenv("COMPANYAPP_NOBROWSER") == "" && os.Getenv("COMPANYAPP_RESTARTED") == "" {
		go func() { time.Sleep(400 * time.Millisecond); openDesktop("http://" + addr) }()
	}
	srv := &http.Server{Handler: g.Handler(), ReadHeaderTimeout: 15 * time.Second}
	if err := srv.Serve(ln); err != nil {
		fmt.Println(err)
	}
}

// regAPI registers an API route and records it, so the self-test sweep covers every
// endpoint automatically as the program grows, instead of a hand-kept list that
// goes stale: the test walks whatever the router registers.
func (g *Gateway) regAPI(mux *http.ServeMux, pattern string, h http.HandlerFunc) {
	g.apiRoutes = append(g.apiRoutes, pattern)
	mux.HandleFunc(pattern, h)
}

// hasArg: هل العلم موجود في سطر الأوامر.
func hasArg(args []string, name string) bool {
	for _, a := range args {
		if a == name {
			return true
		}
	}
	return false
}
