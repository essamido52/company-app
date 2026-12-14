package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type httpDoer interface {
	Do(*http.Request) (*http.Response, error)
}

type candidate struct {
	Prov  Provider
	Acc   Account
	Model string
	Tier  int
}

func (g *Gateway) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

func (g *Gateway) tierOf(model string) int {
	if model == pollModel { // Pollinations anonymous: a light model, never for strong work or code
		return 9
	}
	base := 0
	for _, r := range g.Tiers {
		re := compileCached(r.Match)
		if re != nil && re.MatchString(model) {
			base = r.Tier
			break
		}
	}
	if base == -1 {
		return -1
	}
	g.benchMu.RLock()
	b, ok := g.bench[model]
	g.benchMu.RUnlock()
	if ok && b.Total > 0 { // a real coding test result beats the name guess
		return g.tierOfLocked(model, b)
	}
	return base
}

func (g *Gateway) provByID(id string) (Provider, bool) {
	for _, p := range g.Providers {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// usableAccounts returns the accounts of a provider that may be used, honouring the
// "rotate_accounts" setting (opt-in providers such as Groq only use the first account).
func (g *Gateway) usableAccounts(p Provider) []Account {
	var out []Account
	// Pollinations has no account: only the router's candidate builder gives it the
	// built-in anonymous one (routerAccounts). Every other caller (bench, probe, A/B,
	// playground) sees none, so nothing can spend its 100 daily replies by accident.
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, a := range g.Accounts {
		if a.Provider != p.ID || !a.Enabled {
			continue
		}
		out = append(out, a)
		if !p.RotateAccounts {
			break
		}
	}
	return out
}

// routerAccounts is usableAccounts plus the keyless provider's built-in account.
// hasAnyKey reports whether any provider other than the keyless one has a usable account.
func (g *Gateway) hasAnyKey() bool {
	g.mu.Lock()
	provs := append([]Provider(nil), g.Providers...)
	g.mu.Unlock()
	for _, p := range provs {
		if !p.Enabled || isPollinationsProvider(p) {
			continue
		}
		if len(g.usableAccounts(p)) > 0 {
			return true
		}
	}
	return false
}

func (g *Gateway) routerAccounts(p Provider) []Account {
	if isPollinationsProvider(p) {
		return []Account{pollAnon()}
	}
	return g.usableAccounts(p)
}

func coolKey(p Provider, a Account, model string) string {
	if p.LimitScope == "model" {
		return "acct:" + a.ID + "|" + model
	}
	return "acct:" + a.ID
}

func (g *Gateway) coolUntil(p Provider, a Account, model string) time.Time {
	g.mu.Lock()
	defer g.mu.Unlock()
	if st := g.acc[a.ID]; st != nil && st.Invalid {
		return g.now().Add(time.Hour)
	}
	t := g.cool[coolKey(p, a, model)]
	if t2 := g.cool["model:"+a.ID+"|"+model]; t2.After(t) {
		t = t2
	}
	return t
}

// candidates builds the ordered attempt list for the requested model name.
//
//	""/"auto"       strong models (tier 1..3), strongest first, across all accounts
//	"auto-light"    weak models only (light tasks, never code)
//	"prov|model"    that exact model on that provider
//	anything else   that exact model id on any provider

// bandCandidates answers a ladder rung: "auto-band:lo:hi" asks for the models that
// sit between position lo and hi in the measured strength order, best first. The
// order comes from the benchmark (a real measured score), then from how the model
// did in real runs, and only then from the name-based tier. A model that was never
// measured sorts after every measured one, so a top rung can never land on a model
// nobody tested.
func (g *Gateway) bandCandidates(req string) []candidate {
	parts := strings.Split(strings.TrimPrefix(req, "auto-band:"), ":")
	if len(parts) != 2 {
		return nil
	}
	lo, err1 := strconv.Atoi(parts[0])
	hi, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || lo < 1 || hi < lo {
		return nil
	}
	if !g.hasAnyKey() {
		// no key at all: the keyless free model is the only thing that can work, so the
		// build band falls back to it instead of stopping the run
		return g.candidates("auto")
	}
	type entry struct {
		cand     candidate
		score    float64
		measured bool
		quality  float64
		tier     int
	}
	g.mu.Lock()
	provs := append([]Provider(nil), g.Providers...)
	g.mu.Unlock()
	quality := g.modelQuality()
	var entries []entry
	for _, p := range provs {
		if !p.Enabled {
			continue
		}
		for _, a := range g.usableAccounts(p) {
			g.mu.Lock()
			models := append([]string(nil), g.Models[p.ID]...)
			blocked := map[string]bool{}
			for _, m := range models {
				if g.paidBlocked[p.ID+"/"+m] || g.dropped[p.ID+"/"+m] {
					blocked[m] = true
				}
			}
			g.mu.Unlock()
			for _, m := range models {
				if blocked[m] {
					continue
				}
				g.benchMu.RLock()
				b, has := g.bench[m]
				g.benchMu.RUnlock()
				e := entry{cand: candidate{Prov: p, Acc: a, Model: m}, tier: g.tierOf(m)}
				if has && b.Total > 0 {
					e.measured = true
					e.score = benchRate(b)
				}
				e.quality = quality[m]
				entries = append(entries, e)
			}
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.measured != b.measured {
			return a.measured // a measured model always outranks an unmeasured one
		}
		if a.measured && a.score != b.score {
			return a.score > b.score
		}
		if a.quality != b.quality {
			return a.quality > b.quality
		}
		return a.tier < b.tier
	})
	if len(entries) == 0 {
		return nil
	}
	// A band is a window on the measured ranking, strongest first: rank 1 is the
	// maestro, ranks 7-12 are the builders. A window past the end is empty and
	// stays empty; it never falls back to the weakest model, because that is how
	// the builder and the reviewer ended up on a weak model with few models.
	from, to := lo-1, hi
	if from < 0 {
		from = 0
	}
	if from >= len(entries) {
		return nil
	}
	if to > len(entries) {
		to = len(entries)
	}
	if to <= from {
		return nil
	}
	out := make([]candidate, 0, to-from)
	for _, e := range entries[from:to] {
		out = append(out, e.cand)
	}
	return out
}

// capabilityAr names, in Arabic, the capability a request asked for, so a stop
// message can say what is missing instead of blaming the accounts.
func capabilityAr(req string) string {
	switch {
	case req == "auto-strong":
		return "موديل قوي للمهمة دي"
	case req == "auto-light":
		return "موديل خفيف للمهمة دي"
	case req == "auto-build":
		return "موديل متوسط لشغل البناء"
	case strings.HasPrefix(req, "auto-band:"):
		rng := strings.TrimPrefix(req, "auto-band:")
		return "موديل في درجة القوة " + rng
	case req == "auto" || req == "":
		return "موديل قوي متاح"
	}
	return "الموديل " + req
}

func (g *Gateway) candidates(req string) []candidate {
	if strings.HasPrefix(req, "auto-band:") {
		return g.bandCandidates(req)
	}
	g.mu.Lock()
	provs := append([]Provider(nil), g.Providers...)
	g.mu.Unlock()
	var out []candidate
	avoid := ""
	if i := strings.Index(req, "!avoid="); i >= 0 { // never pick this model (an independent reviewer must differ from the builder)
		avoid, req = req[i+7:], req[:i]
	}
	want, wantProv := req, ""
	if i := strings.Index(req, "|"); i > 0 {
		wantProv, want = req[:i], req[i+1:]
	}
	auto := req == "" || req == "auto" || req == "auto-build" || req == "auto-strong"
	// A fresh install with no key at all: the keyless free provider is the only thing that
	// can answer. Plain chat may fall back to it; building and strong work never do (the
	// owner ruled out running work on a weaker model), so auto-build/auto-strong stay empty.
	keyless := !g.hasAnyKey() // no key at all: the free keyless model is the only way to work
	quality := g.modelQuality()
	taste := g.modelTaste()
	light := req == "auto-light"
	for pi, p := range provs {
		if !p.Enabled || (wantProv != "" && p.ID != wantProv) {
			continue
		}
		for ai, a := range g.routerAccounts(p) {
			g.mu.Lock()
			models := g.Models[p.ID]
			g.mu.Unlock()
			// the keyless provider is never probed (a probe would spend one of its 100
			// daily replies), so its model comes from the provider's own static list
			if len(models) == 0 && isPollinationsProvider(p) {
				models = p.StaticModels
			}
			for _, m := range models {
				t := g.tierOf(m)
				if avoid != "" && m == avoid && !keyless {
					continue
				}
				g.mu.Lock()
				blocked := g.paidBlocked[p.ID+"/"+m] || g.dropped[p.ID+"/"+m]
				g.mu.Unlock()
				if blocked { // paid/unusable models are treated as nonexistent (real error seen before)
					continue
				}
				// z240/241: «مجاني بس» بيتطبق وقت الاختيار، مش وقت جلب القايمة بس.
				// اللي بنعرفه إنه مدفوع (سعر معروف مش صفر، أو مزود فلترته :free) بيتخطى.
				// اللي سعره مش معروف مايتحكمش عليه من اسمه: مزودين كتير طبقاتهم
				// المجانية أسماءها عادية، ورفضها كان هيقفل البرنامج على المستخدم.
				if g.freeOnlyOn() {
					g.mu.Lock()
					knownPaid := g.modelPaid[p.ID+"/"+m]
					g.mu.Unlock()
					if knownPaid || (p.FreeFilter == "openrouter_free" && !strings.HasSuffix(strings.ToLower(m), ":free")) {
						continue
					}
				}
				switch {
				case auto:
					if keyless && t == 9 {
						// the keyless free model: answers plain chat with no key at all
					} else if req == "auto-build" {
						// strong work runs on a strong model or not at all: tier 3 is the
						// medium band the build team uses on purpose, never a fallback
						if t < 1 || t > 3 {
							continue
						}
					} else if t < 1 || t > 2 {
						continue
					}
				case light:
					if t != 9 {
						continue
					}
				default:
					if m != want {
						continue
					}
				}
				rank := t // build team prefers medium models, keeping the strongest for supervisors
				if req == "auto-build" {
					rank = map[int]int{2: 1, 3: 2, 1: 3}[t]
				}
				g.benchMu.RLock()
				b, has := g.bench[m]
				g.benchMu.RUnlock()
				sc := 0
				sp := 0
				if has && b.Total > 0 {
					sc = 6 - int(benchRate(b)*6) // better benchmark score first inside the same tier
					sp = b.MS / 30000            // then faster models first
					if sp > 9 {
						sp = 9
					}
				}
				// real-run quality: a model that keeps failing drops behind one that works
				if q, known := quality[m]; known {
					sc += int((1 - q) * 5)
				}
				// 138: the owner's own ratings, as a tiebreaker inside the same tier. The
				// weight is small on purpose: taste may reorder two equally good models,
				// never move a weaker model ahead of a stronger one.
				if t, ok := taste[m]; ok {
					sc -= int(t * 3)
				}
				// The two agreed rules share one order: provider, then account,
				// then the strongest model of that account. What makes them
				// different is the scope of the cooldown set on a limit:
				//   limit per model   -> only that model cools, so the next attempt
				//                        is the next model on the same account
				//   limit per account -> the whole account cools, so the next attempt
				//                        is the next account, then the next provider
				// Before this the model rank dominated the key, which jumped to
				// another account before trying the same account's next model.
				key := pi*10000000 + ai*1000000 + rank*10000 + sc*100 + sp
				out = append(out, candidate{Prov: p, Acc: a, Model: m, Tier: key})
			}
		}
	}
	// No silent downgrade: when nothing meets the capability the task needs, the
	// list stays empty and the caller says which capability is missing. Running the
	// work on a weaker model is exactly what the owner ruled out.
	sort.SliceStable(out, func(i, j int) bool { return out[i].Tier < out[j].Tier })
	// z246: صحة الموديلات بتأثر على الترتيب: اللي فشل مرتين ورا بعض بيتأخر لآخر
	// السلسلة، وأول ما ينجح بيرجع مكانه. بيتأخر مش بيتشال.
	if len(out) > 1 {
		healthy := make([]candidate, 0, len(out))
		demoted := make([]candidate, 0)
		for _, c := range out {
			if g.mhDemoted(c.Prov.ID, c.Model) {
				demoted = append(demoted, c)
			} else {
				healthy = append(healthy, c)
			}
		}
		if len(demoted) > 0 {
			out = append(healthy, demoted...)
		}
	}
	return out
}

type attemptLog struct {
	Provider string `json:"provider"`
	Account  string `json:"account"`
	Model    string `json:"model"`
	Status   int    `json:"status"`
	Reason   string `json:"reason,omitempty"`
}

func baseURL(p Provider, a Account) string {
	u := p.BaseURL
	for k, v := range a.Extra {
		u = strings.ReplaceAll(u, "{"+k+"}", v)
	}
	return strings.TrimRight(u, "/")
}

func (g *Gateway) setCooldown(p Provider, a Account, model string, d time.Duration, scopeModel bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	key := coolKey(p, a, model)
	if scopeModel {
		key = "model:" + a.ID + "|" + model
	}
	n := g.strikes[key]
	g.strikes[key] = n + 1
	if n > 0 { // repeated limit hits back off exponentially, max 6h
		for i := 0; i < n && d < 6*time.Hour; i++ {
			d *= 2
		}
		if d > 6*time.Hour {
			d = 6 * time.Hour
		}
	}
	g.cool[key] = g.now().Add(d)
}

func (g *Gateway) markOK(a Account, p Provider, model string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	st := g.acc[a.ID]
	if st == nil {
		st = &accState{}
		g.acc[a.ID] = st
	}
	st.Requests++
	st.LastOK = g.now()
	st.LastError = ""
	g.lastUsed, g.lastUsedProv = model, p.ID
	g.usage[p.ID+"/"+model]++
	g.async(g.saveState)
	delete(g.strikes, coolKey(p, a, model))
}

// noteRateLimit reads the provider's own remaining-quota headers and cools the
// account+model BEFORE the limit runs out, so the next request switches early
// instead of eating a 429. Providers that send no headers are untouched.
func (g *Gateway) noteRateLimit(a Account, p Provider, model string, h http.Header) {
	rem := h.Get("X-RateLimit-Remaining-Requests")
	if rem == "" {
		rem = h.Get("X-RateLimit-Remaining")
	}
	if rem == "" {
		return
	}
	n, err := strconv.Atoi(strings.TrimSpace(rem))
	if err != nil || n > 1 {
		return
	}
	d := time.Duration(p.CooldownSec) * time.Second
	if rs := h.Get("X-RateLimit-Reset-Requests"); rs != "" {
		if sec, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(rs, "s"))); err == nil && sec > 0 {
			d = time.Duration(sec) * time.Second
		}
	}
	g.mu.Lock()
	g.cool[coolKey(p, a, model)] = g.now().Add(d)
	g.mu.Unlock()
	g.updateLog("preemptive switch: " + p.ID + "/" + a.Label + "/" + model + " near limit, cooling " + d.String())
}

func (g *Gateway) markFail(a Account, msg string, invalid bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	st := g.acc[a.ID]
	if st == nil {
		st = &accState{}
		g.acc[a.ID] = st
	}
	st.Failures++
	st.LastError = msg
	if invalid {
		st.Invalid = true
	}
}

func retryAfter(h http.Header, def time.Duration) time.Duration {
	if v := h.Get("Retry-After"); v != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
			return time.Duration(n) * time.Second
		}
		if t, err := http.ParseTime(v); err == nil {
			if d := time.Until(t); d > 0 {
				return d
			}
		}
	}
	return def
}

var keyLike = regexp.MustCompile(`(?i)(sk-[A-Za-z0-9_\-]{8,}|nvapi-[A-Za-z0-9_\-]{8,}|gsk_[A-Za-z0-9]{8,}|AIza[0-9A-Za-z_\-]{20,}|Bearer\s+[A-Za-z0-9._\-]{12,})`)

func redact(s string) string { return keyLike.ReplaceAllString(s, "[محجوب]") }

func (g *Gateway) earliestReady(cs []candidate) time.Time {
	var best time.Time
	for _, c := range cs {
		t := g.coolUntil(c.Prov, c.Acc, c.Model)
		if best.IsZero() || t.Before(best) {
			best = t
		}
	}
	return best
}

// Proxy forwards one OpenAI chat-completions request with failover.
// callTap copies what the gateway writes back, so the owner can see the whole response.
// It never changes a byte: it only reads alongside the real writer.
type callTap struct {
	http.ResponseWriter
	buf    bytes.Buffer
	limit  int
	status int
}

func (t *callTap) WriteHeader(code int) {
	if t.status == 0 {
		t.status = code
	}
	t.ResponseWriter.WriteHeader(code)
}

func (t *callTap) Write(b []byte) (int, error) {
	if room := t.limit - t.buf.Len(); room > 0 {
		if len(b) > room {
			t.buf.Write(b[:room])
		} else {
			t.buf.Write(b)
		}
	}
	return t.ResponseWriter.Write(b)
}

func (t *callTap) Flush() {
	if f, ok := t.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// fallbackFrom: اسم المزود الأول اللي اتجرب وفشل، لو مزود تاني هو اللي رد.
// بترجع فاضي لما يكون أول محاولة هي نفسها اللي نجحت (يعني مفيش failover).
func fallbackFrom(tried []attemptLog, okProv string) string {
	if len(tried) < 1 || okProv == "" {
		return ""
	}
	first := tried[0].Provider
	if first == "" || first == okProv {
		return ""
	}
	return first
}

func (g *Gateway) Proxy(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if err != nil {
		http.Error(w, "قراءة الطلب فشلت", 400)
		return
	}
	var req map[string]any
	if err := json.Unmarshal(body, &req); err != nil {
		writeErr(w, 400, "الطلب مش JSON سليم")
		return
	}
	// every call is recorded, whatever the caller: the whole request and the whole
	// response, with the model, the time and the error if there is one
	tap := &callTap{ResponseWriter: w, limit: 100 << 10}
	w = tap
	recStart := time.Now()
	recProject := r.Header.Get("X-Project")
	recModel, recProvider := "", ""
	defer func() {
		rec := reqRec{
			At:        time.Now().Format("2006-01-02 15:04:05"),
			Path:      r.URL.Path,
			Project:   recProject,
			Requested: func() string { v, _ := req["model"].(string); return v }(),
			Model:     recModel,
			Provider:  recProvider,
			Status:    tap.status,
			Ms:        time.Since(recStart).Milliseconds(),
			Request:   string(body),
			Response:  tap.buf.String(),
		}
		if tap.status >= 400 {
			rec.Err = "HTTP " + strconv.Itoa(tap.status)
		}
		if v, ok := req["stream"].(bool); ok {
			rec.Stream = v
		}
		g.recordCallFull(rec)
	}()
	// Stream E3 wiring: one local trace per request, spans for each step. Nothing leaves the machine.
	var tr *Trace
	traceModel := ""
	if proj := r.Header.Get("X-Project"); proj != "" && validProjectName(proj) {
		tr = g.StartTrace(proj)
	}
	traceBegin := time.Now()
	defer func() {
		if tr != nil {
			tr.Span("request", traceBegin, nil, nil)
			tr.End(traceModel, nil)
		}
	}()
	reqModel, _ := req["model"].(string)
	stream, _ := req["stream"].(bool)
	st := g.getSettings()
	piiRedacted := st.RedactPII && redactRequestPII(req)
	if st.SemCache && !stream {
		if msgs, ok := req["messages"].([]any); ok {
			if body, hit := g.cacheLookup(reqModel, msgs); hit {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Cache", "hit")
				w.WriteHeader(200)
				w.Write(body)
				return
			}
		}
	}
	// The budget belongs to the owner, so a request cannot dodge it by leaving the
	// project name out or by inventing a new one: no name means the default
	// project, and a name with no rule of its own falls under the default rule.
	projName := quotaDefaultProject
	if proj := r.Header.Get("X-Project"); proj != "" {
		if !validProjectName(proj) {
			writeErr(w, 400, projectNameHint)
			return
		}
		projName = proj
		g.injectRules(req, proj)
	}
	if blocked, qs := g.quotaBlock(projName); blocked {
		w.Header().Set("X-Quota", "full")
		writeErr(w, 429, qs.Message)
		return
	}
	defer g.quotaAddRequest(projName, 0)
	routeBegin := time.Now()
	cs := g.candidates(reqModel)
	prompt := promptText(req)
	cs = g.applySpecialization(prompt, cs)
	if tr != nil {
		tr.Span("routing", routeBegin, nil, map[string]string{"candidates": strconv.Itoa(len(cs)), "requested": reqModel})
	}
	if len(cs) == 0 {
		// 156: مفيش حساب متظبط خالص ≠ «مفيش موديل للقدرة دي». الحالة الأولى كانت
		// بتتقال كأنها مشكلة موديل، والمستخدم معندوش أصلاً مفتاح يحطه.
		if len(g.Accounts) == 0 {
			writeErr(w, 503, msgNoAccounts+" الخطوة الجاية: افتح صفحة الموديلات وضيف مفتاح أو فعّل حساب.")
			return
		}
		// say what is actually missing: the capability, not a generic "no model"
		writeErr(w, 503, "مفيش "+capabilityAr(reqModel)+" متاح دلوقتي. المشكلة مش في الحساب: الطلب محتاج قدرة معيّنة ومفيش موديل مطابق لها متاح أو مستنفد حده. جرّب تاني بعد شوية أو زوّد موديل بالدرجة المطلوبة.")
		return
	}
	var tried []attemptLog
	clientErrs := 0
	start := g.now()
	chosen, doneOK := "", false
	if prompt != "" {
		defer func() { g.recordSpec(prompt, chosen, doneOK, g.now().Sub(start).Milliseconds()) }()
	}
	for _, c := range cs {
		if g.now().Before(g.coolUntil(c.Prov, c.Acc, c.Model)) {
			continue
		}
		req["model"] = c.Model
		chosen = c.Model
		recModel, recProvider = c.Model, c.Prov.ID
		traceModel = c.Model
		attemptBegin := time.Now()
		nb, _ := json.Marshal(req)
		ctx := r.Context()
		if !stream {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, 240*time.Second)
			defer cancel()
		}
		var resp *http.Response
		var waited time.Duration
		if isPollinationsProvider(c.Prov) {
			if pollPromptChars(req) > pollMaxPromptLen { // the provider would answer 413: do not spend a reply
				tried = append(tried, attemptLog{c.Prov.ID, c.Acc.Label, c.Model, 413, "too_long"})
				continue
			}
			resp, waited, err = g.pollPost(ctx, c.Prov, req)
			if waited > 0 {
				// the free model's queue gap is its own span: a trace that counts it as call
				// time reads as "no gap and a slow model", which is the opposite of the truth
				if tr != nil {
					tr.SpanBetween("poll_wait", attemptBegin, attemptBegin.Add(waited), nil,
						map[string]string{"sec": strconv.FormatFloat(waited.Seconds(), 'f', 1, 64)})
				}
				attemptBegin = attemptBegin.Add(waited)
			}
			if reason, ok := g.pollSkip(c, err); ok {
				tried = append(tried, attemptLog{c.Prov.ID, c.Acc.Label, c.Model, 0, reason})
				continue
			}
		} else if isPuterProvider(c.Prov) {
			resp, err = g.puterChat(ctx, c.Acc.Key, req)
		} else {
			var up *http.Request
			up, _ = http.NewRequestWithContext(ctx, "POST", baseURL(c.Prov, c.Acc)+"/chat/completions", bytes.NewReader(nb))
			up.Header.Set("Content-Type", "application/json")
			up.Header.Set("Authorization", "Bearer "+c.Acc.Key)
			resp, err = g.client.Do(up)
		}
		if err != nil {
			if r.Context().Err() != nil {
				return
			}
			g.setCooldown(c.Prov, c.Acc, c.Model, 30*time.Second, true)
			g.markFail(c.Acc, "اتصال: "+redact(err.Error()), false)
			tried = append(tried, attemptLog{c.Prov.ID, c.Acc.Label, c.Model, 0, "network"})
			continue
		}
		if tr != nil {
			var aerr error
			if resp.StatusCode != 200 {
				aerr = fmt.Errorf("status %d", resp.StatusCode)
			}
			tr.Span("attempt", attemptBegin, aerr, map[string]string{"provider": c.Prov.ID, "model": c.Model, "status": strconv.Itoa(resp.StatusCode)})
		}
		if resp.StatusCode == 200 && !stream {
			// A gateway can answer 200 with an HTML error page or a plain text
			// sentence. That is a failed attempt, not a success: check the first
			// bytes before anything is written to the client.
			br := bufio.NewReader(resp.Body)
			head, _ := br.Peek(512)
			trimmed := bytes.TrimSpace(head)
			if len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[') {
				resp.Body.Close()
				// a model that answers 200 with text instead of JSON does it every time: park that
				// model for a long while so the run moves to another one, not one minute
				g.setCooldown(c.Prov, c.Acc, c.Model, 30*time.Minute, true)
				g.mhNoteFail(c.Prov.ID, c.Model, "رد مش JSON (200)")
				g.markFail(c.Acc, "رد مش JSON (200)", false)
				tried = append(tried, attemptLog{c.Prov.ID, c.Acc.Label, c.Model, 200, "bad_body"})
				continue
			}
			resp.Body = struct {
				io.Reader
				io.Closer
			}{br, resp.Body}
		}
		if resp.StatusCode == 200 {
			g.markOK(c.Acc, c.Prov, c.Model)
			g.noteRateLimit(c.Acc, c.Prov, c.Model, resp.Header)
			for k, vs := range resp.Header {
				lk := strings.ToLower(k)
				if lk == "content-type" || lk == "cache-control" || strings.HasPrefix(lk, "x-ratelimit") {
					for _, v := range vs {
						w.Header().Add(k, v)
					}
				}
			}
			g.mhNoteOK(c.Prov.ID, c.Model)
			w.Header().Set("X-Gateway-Provider", c.Prov.ID)
			w.Header().Set("X-Gateway-Account", c.Acc.Label)
			w.Header().Set("X-Gateway-Model", c.Model)
			// 154: مزود المستخدم اتجرب وفشل، ومزود تاني هو اللي رد. بنقولها في
			// هيدر عشان الواجهة تقولها للمستخدم في سطر واحد، وما تتقالش خالص
			// لما يكون الرد من مزود المستخدم نفسه أو لما يكون مفيش مفتاح من الأصل.
			if from := fallbackFrom(tried, c.Prov.ID); from != "" {
				w.Header().Set("X-Zaynox-Fallback-From", from)
			}
			if piiRedacted {
				w.Header().Set("X-PII-Redacted", "1")
			}
			w.WriteHeader(200)
			if st.SemCache && !stream {
				if msgs, ok := req["messages"].([]any); ok {
					body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
					resp.Body.Close()
					g.cacheStore(reqModel, msgs, body)
					g.saveSemCache()
					w.Write(body)
					tried = append(tried, attemptLog{c.Prov.ID, c.Acc.Label, c.Model, 200, ""})
					doneOK = true
					g.logRequest(reqModel, tried, g.now().Sub(start), "ok")
					return
				}
			}
			if projName != "" && !stream && g.quotaHasTokenBudget(projName) {
				// only when the owner set a token budget: read the body to count the
				// tokens the provider itself reported, then pass it on unchanged
				b, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
				resp.Body.Close()
				g.quotaAddTokens(projName, quotaTokensFromBody(b))
				w.Write(b)
				tried = append(tried, attemptLog{c.Prov.ID, c.Acc.Label, c.Model, 200, ""})
				doneOK = true
				g.logRequest(reqModel, tried, g.now().Sub(start), "ok")
				return
			}
			if projName != "" && g.quotaHasTokenBudget(projName) {
				// streaming counts too: the provider's usage chunk, when it sends
				// one, lands in the stream and is added after the last byte
				copyFlushTokens(w, resp.Body, func(n int) { g.quotaAddTokens(projName, n) })
			} else {
				copyFlush(w, resp.Body)
			}
			resp.Body.Close()
			tried = append(tried, attemptLog{c.Prov.ID, c.Acc.Label, c.Model, 200, ""})
			doneOK = true
			g.logRequest(reqModel, tried, g.now().Sub(start), "ok")
			return
		}
		eb, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		reason := g.classify(c, resp.StatusCode, resp.Header, string(eb))
		tried = append(tried, attemptLog{c.Prov.ID, c.Acc.Label, c.Model, resp.StatusCode, reason})
		if reason == "client_error" {
			clientErrs++
		}
		// our request is probably wrong, but a gateway can answer 400 for one broken model: only stop after 3 models agree
		if reason == "client_error" && (clientErrs >= 3 || c.Prov.ID != "custom") {
			g.logRequest(reqModel, tried, g.now().Sub(start), "client_error")
			for k, vs := range resp.Header {
				if strings.ToLower(k) == "content-type" {
					w.Header().Set(k, vs[0])
				}
			}
			w.WriteHeader(resp.StatusCode)
			w.Write([]byte(redact(string(eb))))
			return
		}
	}
	// everything exhausted: with no internet at all, park the request instead of losing it
	if g.queueIfOffline(w, r.URL.Path, body, tried, stream) {
		g.logRequest(reqModel, tried, g.now().Sub(start), "queued")
		return
	}
	g.logRequest(reqModel, tried, g.now().Sub(start), "paused")
	// 156: ولا محاولة واحدة = مفيش حساب أو موديل يخدم الطلب. ده مش «الـlimit خلص»،
	// والتصنيف القديم كان بيقول للمستخدم يستنى ثانيتين ويبعت تاني بنفس الحساب
	// اللي أصلاً مش موجود.
	// Say what actually happened. A rejected key or a server error is not a limit,
	// and telling the owner to wait for a limit to reset would hide the real fault.
	limitOnly, authFails, otherFails, timeFails := true, 0, 0, 0
	for _, t := range tried {
		switch t.Reason {
		case "limit", "credits", "model_gone":
		case "auth":
			authFails++
			limitOnly = false
		case "network", "bad_body":
			otherFails++
			limitOnly = false
		case "timeout":
			otherFails++
			timeFails++
			limitOnly = false
		default:
			if t.Reason != "" {
				otherFails++
				limitOnly = false
			}
		}
	}
	if !limitOnly {
		// 34: الرسالة بتقول أنهي مزود، وبوضوح: مش موصول / رد مش JSON / مفتاح مرفوض.
		// ومفيش «9 محاولة»: الجمع بيتكتب صح.
		netFails, bodyFails := 0, 0
		var provs []string
		seen := map[string]bool{}
		for _, t := range tried {
			switch t.Reason {
			case "network":
				netFails++
			case "bad_body":
				bodyFails++
			}
			if t.Provider != "" && !seen[t.Provider] {
				seen[t.Provider] = true
				provs = append(provs, t.Provider)
			}
		}
		// رقم واحد للمحاولات: العدد الفعلي اللي اتجرب، مش رقم لكل سبب
		msg := "كل المحاولات فشلت بعد " + arPlural(len(tried), "محاولة", "محاولتين", "محاولات") + "."
		if len(provs) > 0 {
			msg += " المزودين اللي اتجربوا: " + strings.Join(provs, "، ") + "."
		}
		if netFails > 0 {
			msg += " السبب: اتصالنا بالمزود فشل (المزود مش موصول)."
		}
		if authFails > 0 {
			msg += " السبب: المفتاح مرفوض (401/403)."
		}
		if bodyFails > 0 {
			msg += " السبب: المزود رد بصيغة مش مفهومة."
		}
		if timeFails > 0 {
			msg += " السبب: المزود مردش في الوقت المحدد."
		}
		if otherFails > bodyFails {
			msg += " السبب: المزود رجّع خطأ."
		}
		switch {
		case netFails > 0 && authFails == 0:
			msg += " الخطوة الجاية: المزود مش موصول — افتح صفحة الموديلات وشوف حالته، أو بدّل لمزود تاني."
		case authFails > 0:
			msg += " الخطوة الجاية: افتح صفحة الموديلات وجرّب المفتاح، أو بدّل الحساب."
		case timeFails > 0:
			msg += " الخطوة الجاية: جرّب تاني، ولو اتكرر بدّل المزود من صفحة الموديلات."
		case bodyFails > 0:
			msg += " الخطوة الجاية: المزود بيرد بصيغة غلط — جرّب موديل تاني من صفحة الموديلات."
		default:
			msg += " الخطوة الجاية: بص على الحسابات أو المزود في صفحة الموديلات."
		}
		w.Header().Set("Retry-After", "30")
		writeJSONType(w, 503, "all_attempts_failed", msg, tried)
		return
	}
	ready := g.earliestReady(cs)
	wait := time.Until(ready)
	if wait < 0 {
		wait = 5 * time.Second
	}
	w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
	msg := "كل الموديلات المناسبة خلصت الـ limit دلوقتي. الشغل واقف ومتحفوظ، وهيكمل لما أقرب limit يتجدد"
	if ready.After(g.now()) {
		msg += " (حوالي " + ready.Format("15:04") + ")"
	}
	writeJSON503(w, msg+".", tried)
}

// classify turns an upstream error into cooldowns. It returns a short reason.
func (g *Gateway) classify(c candidate, status int, h http.Header, body string) string {
	def := time.Duration(c.Prov.CooldownSec) * time.Second
	if def <= 0 {
		def = 60 * time.Second
	}
	switch {
	case c.Prov.ID == pollProviderID && (status == 402 || status == 429):
		// its free limit (per IP, shared with anything else on this connection): wait for
		// the time it names, the model is not paid and not gone
		d := retryAfter(h, def)
		g.setCooldown(c.Prov, c.Acc, c.Model, d, false)
		g.mhNoteFail(c.Prov.ID, c.Model, "حد المزود المجاني ("+strconv.Itoa(status)+")، بيتفتح بعد "+d.Round(time.Second).String())
		return "limit"
	case c.Prov.ID == pollProviderID && (status == 413 || status == 422):
		g.mhNoteFail(c.Prov.ID, c.Model, "المزود رفض الطول ("+strconv.Itoa(status)+"): الـprompt لحد 16000 حرف والرد لحد 1500 token")
		return "limit"
	case (status == 429 || status == 503 || status == 529) && busyModelSignal(body):
		// 14: the model itself is under pressure, not the account's quota. Cool that
		// model briefly and keep the account healthy, so the next attempt is another
		// model on the same key instead of a false "your account hit its limit".
		g.setCooldown(c.Prov, c.Acc, c.Model, 45*time.Second, true)
		g.mhNoteFail(c.Prov.ID, c.Model, "الموديل عليه ضغط دلوقتي، بنجرب موديل تاني")
		return "busy"
	case status == 429:
		d := retryAfter(h, def)
		g.setCooldown(c.Prov, c.Acc, c.Model, d, c.Prov.LimitScope == "model")
		g.markFail(c.Acc, "limit", false)
		return "limit"
	case status == 403 && c.Prov.ID == "custom": // a gateway answers 403 per model (no license), the key itself is fine
		g.setCooldown(c.Prov, c.Acc, c.Model, 6*time.Hour, true)
		return "model_gone"
	case status == 401 || status == 403:
		if reason, paid := paidModelSignal(c.Prov.ID, status, body); paid {
			g.blockPaid(c.Prov, c.Model, reason)
			g.setCooldown(c.Prov, c.Acc, c.Model, 6*time.Hour, true)
			return "credits"
		}
		if status == 403 {
			if reason, gone := unusableModelSignal(c.Prov.ID, status, body); gone { // model unusable for this key: drop it, key stays valid
				g.dropModel(c.Prov, c.Model, reason)
				g.setCooldown(c.Prov, c.Acc, c.Model, 6*time.Hour, true)
				g.mhNoteFail(c.Prov.ID, c.Model, reason)
				return "model_gone"
			}
		}
		g.markFail(c.Acc, "المفتاح مرفوض ("+strconv.Itoa(status)+")", true)
		return "auth"
	case status == 402 && c.Prov.ID == "custom":
		g.setCooldown(c.Prov, c.Acc, c.Model, 6*time.Hour, true)
		g.mhNoteFail(c.Prov.ID, c.Model, "المزود رد 402 (مدفوع أو خلص)")
		return "model_gone"
	case status == 402 && c.Prov.ID == "huggingface":
		// HF router: 402 means the account's free monthly credits are exhausted and
		// they reset monthly, not that the model is paid: cool the account down, never block the model.
		g.setCooldown(c.Prov, c.Acc, c.Model, 24*time.Hour, false)
		g.markFail(c.Acc, "الرصيد الشهري المجاني خلص (بيتحدد كل شهر)", false)
		return "credits"
	case status == 402:
		g.blockPaid(c.Prov, c.Model, "الرصيد خلص (402)")
		g.setCooldown(c.Prov, c.Acc, c.Model, 6*time.Hour, false)
		g.markFail(c.Acc, "الرصيد خلص", false)
		return "credits"
	case status == 400 && c.Prov.ID == "custom": // gateway models that are unavailable often answer 400
		g.setCooldown(c.Prov, c.Acc, c.Model, time.Hour, true)
		g.mhNoteFail(c.Prov.ID, c.Model, "المزود رد 400 (الموديل مش متاح)")
		return "client_error"
	case status == 400 || status == 404 || status == 410:
		if reason, gone := unusableModelSignal(c.Prov.ID, status, body); gone {
			g.dropModel(c.Prov, c.Model, reason)
			g.setCooldown(c.Prov, c.Acc, c.Model, 6*time.Hour, true)
			return "model_gone"
		}
		if status == 400 {
			g.markFail(c.Acc, fmt.Sprintf("رفض الطلب %d: %s", status, redact(truncate(body, 160))), false)
			return "client_error"
		}
		g.setCooldown(c.Prov, c.Acc, c.Model, time.Hour, true)
		return "model_gone"
	case status == 408 || status == 504:
		// 156: المزود مردش في الوقت. ده مش «المزود رجّع خطأ»، وله نص وخطوة مختلفين.
		g.setCooldown(c.Prov, c.Acc, c.Model, 30*time.Second, true)
		g.markFail(c.Acc, fmt.Sprintf("مردش في الوقت (%d)", status), false)
		return "timeout"
	case status >= 500 || status == 409:
		g.setCooldown(c.Prov, c.Acc, c.Model, 30*time.Second, true)
		g.markFail(c.Acc, fmt.Sprintf("خطأ من المزود %d", status), false)
		// z246: صحة الموديل بتتسجل من الخطأ الحقيقي، فالتكرار بيأخره في السلسلة.
		g.mhNoteFail(c.Prov.ID, c.Model, fmt.Sprintf("المزود رد %d", status))
		return "server"
	}
	g.markFail(c.Acc, fmt.Sprintf("رفض الطلب %d: %s", status, redact(truncate(body, 160))), false)
	return "client_error"
}

func truncate(s string, n int) string {
	return utf8clip(s, n) // provider error bodies can be Arabic; never cut a character
}

// copyFlushTokens streams the body to the client unchanged and watches the tail
// for the usage object a provider reports, so a streamed request counts against
// the project's token budget exactly like a non-streamed one. The stream is
// never buffered whole: only the last 64KB is kept for the usage scan.
func copyFlushTokens(w http.ResponseWriter, r io.Reader, onUsage func(int)) {
	fl, _ := w.(http.Flusher)
	buf := make([]byte, 8192)
	var tail []byte
	const keep = 64 << 10
	for {
		n, err := r.Read(buf)
		if n > 0 {
			w.Write(buf[:n])
			if fl != nil {
				fl.Flush()
			}
			tail = append(tail, buf[:n]...)
			if len(tail) > keep {
				tail = tail[len(tail)-keep:]
			}
		}
		if err != nil {
			break
		}
	}
	if n := quotaTokensFromStream(tail); n > 0 && onUsage != nil {
		onUsage(n)
	}
}

func copyFlush(w http.ResponseWriter, r io.Reader) {
	fl, _ := w.(http.Flusher)
	buf := make([]byte, 8192)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			w.Write(buf[:n])
			if fl != nil {
				fl.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": msg, "type": "gateway_error"}})
}

// writeJSONType is writeJSON503 with the failure named, so the caller can tell a
// real limit from a rejected key or a broken provider.
func writeJSONType(w http.ResponseWriter, code int, kind, msg string, tried []attemptLog) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": msg, "type": kind, "attempts": tried}})
}

func writeJSON503(w http.ResponseWriter, msg string, tried []attemptLog) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(503)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": msg, "type": "all_limits_exhausted", "attempts": tried}})
}

var reCache = map[string]*regexp.Regexp{}
var reMu sync.Mutex

func compileCached(s string) *regexp.Regexp {
	reMu.Lock()
	defer reMu.Unlock()
	if r, ok := reCache[s]; ok {
		return r
	}
	r, err := regexp.Compile(s)
	if err != nil {
		r = nil
	}
	reCache[s] = r
	return r
}

// اسم المشروع بيبقى اسم فولدر على قرص المستخدم، فالقاعدة هنا هي قاعدة اسم فولدر
// على ويندوز: عربي وإنجليزي وأرقام و- و_ والمسافة والنقطة في النص، وممنوع اللي
// بيكسر المسار والأسماء المحجوزة والنقطة أو المسافة في الآخر.
var projectNameRe = regexp.MustCompile(`^[\p{L}\p{N}_.\- ]{1,64}$`)

// projectNameHint: الرسالة اللي بتوصل للمستخدم لما الاسم يترفض. بتقول المسموح
// والممنوع بالظبط، لأن الرسالة القديمة كانت بتقول «إنجليزي بس» بعد ما العربي بقى مسموح.
const projectNameHint = `اسم المشروع: حروف عربي أو إنجليزي أو أرقام أو - أو _ أو مسافة. ممنوع / \ : * ? " < > | أو الأسماء المحجوزة زي CON.`

// أسماء محجوزة على ويندوز: فولدر بالاسم ده مستحيل يتعمل.
var reservedProjectNames = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true,
	"COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true,
	"LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// validProjectName: المكان الوحيد اللي بيقرر إذا كان الاسم يصلح يبقى فولدر.
func validProjectName(s string) bool {
	if !projectNameRe.MatchString(s) {
		return false
	}
	if strings.TrimSpace(s) == "" {
		return false
	}
	if strings.HasSuffix(s, ".") || strings.HasSuffix(s, " ") {
		return false
	}
	base := s
	if i := strings.Index(base, "."); i > 0 {
		base = base[:i]
	}
	return !reservedProjectNames[strings.ToUpper(strings.TrimSpace(base))]
}

// injectRules adds core + project rules and the lessons relevant to the last user message.
func (g *Gateway) injectRules(req map[string]any, project string) {
	rules, err := LoadRules(g.P.Root, filepath.Join(g.P.Root, "projects", project))
	if err != nil {
		return
	}
	var lessons []Lesson
	if g.Mem != nil {
		task := ""
		if msgs, ok := req["messages"].([]any); ok {
			for i := len(msgs) - 1; i >= 0; i-- {
				if m, ok := msgs[i].(map[string]any); ok && m["role"] == "user" {
					task, _ = m["content"].(string)
					break
				}
			}
		}
		lessons, _ = g.Mem.RelevantLessons(task, 5)
	}
	sys := BuildSystemPrompt(rules, lessons)
	// Stream E4 wiring: compress the rules/system block only, never the user's own words.
	if len(sys) > 4000 {
		if cr := compressPrompt(sys); cr.SavedPercent >= 8 && cr.AfterBytes > 0 {
			g.logPromptCompress(cr)
			sys = cr.Text
		}
	}
	injectSystem(req, sys)
}

// arPlural writes the Arabic plural correctly instead of "9 محاولة".
func arPlural(n int, one, two, many string) string {
	switch {
	case n == 1:
		return one + " واحدة"
	case n == 2:
		return two
	default:
		return strconv.Itoa(n) + " " + many
	}
}
