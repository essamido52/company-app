package app

// A36 part 3: the program asks one of its own providers for a candidate diff, per finding.
//
// The model's answer is only a candidate. It names a line range and the replacement lines;
// the program takes the old lines from the file itself, so the stored diff is exact by
// construction. A candidate then goes down the same road as any diff: shown as it is, approved
// by the owner by hash, applied with checks before and after, rolled back if a green check
// turns red. Nothing here applies anything. An answer that cannot be read, or that does not
// fit the file, marks the finding as a failed proposal with the reason, and that stays on
// record. Code sent to a model has key-looking values masked.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	selfGenMax    = 5  // proposals per round, whatever the caller asks
	selfGenWindow = 20 // lines of context on each side of the finding
	selfGenModel  = "auto-strong"
)

type selfGenUsage struct {
	Prompt     int      `json:"prompt_tokens"`
	Completion int      `json:"completion_tokens"`
	Cost       *float64 `json:"cost,omitempty"` // only when the provider reported one
}

type selfGenRec struct {
	ID     string       `json:"id"`
	Path   string       `json:"path"`
	Status string       `json:"status"` // proposed | failed
	Reason string       `json:"reason"` // why the change, or why it failed
	Model  string       `json:"model,omitempty"`
	Usage  selfGenUsage `json:"usage"`
	Ms     int64        `json:"ms"`
	At     string       `json:"at"`
	Tries  int          `json:"tries"`
}

type selfGenStore struct {
	Items map[string]selfGenRec `json:"items"`
}

func (g *Gateway) genPath() string { return filepath.Join(g.P.Data(), "selfaudit_gen.json") }

func (g *Gateway) genLoad() selfGenStore {
	var st selfGenStore
	readJSON(g.genPath(), &st)
	if st.Items == nil {
		st.Items = map[string]selfGenRec{}
	}
	return st
}

// selfGenFn is swappable so a test can answer without a real model.
var selfGenFn func(ctx context.Context, g *Gateway, msgs []Msg) (text, model string, u selfGenUsage, err error)

// genLLM calls a model through the gateway like every other call (failover, limits, call log)
// and keeps the usage the provider reported.
func (g *Gateway) genLLM(ctx context.Context, msgs []Msg) (string, string, selfGenUsage, error) {
	if selfGenFn != nil {
		return selfGenFn(ctx, g, msgs)
	}
	var ms []map[string]string
	for _, m := range msgs {
		ms = append(ms, map[string]string{"role": m.Role, "content": m.Content})
	}
	b, _ := json.Marshal(map[string]any{"model": selfGenModel, "messages": ms})
	req := httptest.NewRequest("POST", "http://127.0.0.1/v1/chat/completions", bytes.NewReader(b)).WithContext(ctx)
	rec := httptest.NewRecorder()
	g.Proxy(rec, req)
	if rec.Code == 503 {
		return "", "", selfGenUsage{}, errNoModels
	}
	if rec.Code != 200 {
		return "", "", selfGenUsage{}, fmt.Errorf("الموديلات رجّعت خطأ %d: %s", rec.Code, redact(strings.TrimSpace(rec.Body.String())))
	}
	var out struct {
		Model   string       `json:"model"`
		Usage   selfGenUsage `json:"usage"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Choices) == 0 {
		return "", "", selfGenUsage{}, errors.New("رد الموديل مش مفهوم")
	}
	return out.Choices[0].Message.Content, out.Model, out.Usage, nil
}

// genHasProvider says whether anything could answer: an enabled provider with a usable account.
func (g *Gateway) genHasProvider() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, p := range g.Providers {
		if !p.Enabled {
			continue
		}
		for _, a := range g.Accounts {
			if st := g.acc[a.ID]; a.Provider == p.ID && a.Enabled && (st == nil || !st.Invalid) {
				return true
			}
		}
	}
	return false
}

// genMask hides key-looking values in a line before it leaves for a model.
func genMask(l string) string {
	l = selfKeyRe.ReplaceAllString(l, "[محجوب]")
	return selfSecretRe.ReplaceAllStringFunc(l, func(m string) string {
		i := strings.IndexAny(m, "\"'")
		if i < 0 {
			return m
		}
		return m[:i] + `"[محجوب]"`
	})
}

func genPrompt(f auditFinding, lines []string) (string, int, int) {
	lo := max(1, f.Line-selfGenWindow)
	hi := min(len(lines), f.Line+selfGenWindow)
	var b strings.Builder
	for i := lo; i <= hi; i++ {
		b.WriteString(strconv.Itoa(i) + ": " + genMask(lines[i-1]) + "\n")
	}
	user := "File: " + f.Path + "\nFinding (" + f.Rule + ", line " + strconv.Itoa(f.Line) + "): " + f.Title + "\nSuggested direction: " + f.Proposal +
		"\n\nLines (number: text):\n" + b.String() +
		"\nReply with ONE JSON object and nothing else: {\"start\":N,\"end\":N,\"new\":[\"replacement line\",...],\"reason\":\"why this change\"}. " +
		"start and end are line numbers from the list above that you replace. \"new\" has the replacement lines without line numbers. Keep the change as small as possible and keep the code compiling. " +
		"If you cannot fix it safely, reply {\"start\":0,\"end\":0,\"new\":[],\"reason\":\"why not\"}."
	return user, lo, hi
}

const genSystem = "You propose one small, exact code change for a reported finding. You never invent files. You answer with a single JSON object only."

// genParse reads the first JSON object in the answer.
func genParse(text string) (start, end int, nw []string, reason string, err error) {
	i, j := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if i < 0 || j <= i {
		return 0, 0, nil, "", errors.New("الرد مفيهوش JSON مقروء")
	}
	var o struct {
		Start  int      `json:"start"`
		End    int      `json:"end"`
		New    []string `json:"new"`
		Reason string   `json:"reason"`
	}
	if e := json.Unmarshal([]byte(text[i:j+1]), &o); e != nil {
		return 0, 0, nil, "", errors.New("الرد JSON مش مقروء: " + e.Error())
	}
	return o.Start, o.End, o.New, strings.TrimSpace(o.Reason), nil
}

// genOne asks for one candidate and stores it as an unapproved diff, or records why not.
func (g *Gateway) genOne(ctx context.Context, dir string, f auditFinding) selfGenRec {
	rec := selfGenRec{ID: f.ID, Path: f.Path, At: time.Now().Format("2006-01-02 15:04:05"), Status: "failed"}
	fail := func(why string) selfGenRec { rec.Reason = why; return rec }
	abs, ok := safeRel(dir, f.Path)
	if !ok {
		return fail("مسار مش سليم")
	}
	b, err := os.ReadFile(abs)
	if err != nil {
		return fail("الملف مش بيتقري")
	}
	lines, _ := splitKeep(b)
	user, lo, hi := genPrompt(f, lines)
	start := time.Now()
	text, model, usage, err := g.genLLM(ctx, []Msg{{Role: "system", Content: genSystem}, {Role: "user", Content: user}})
	rec.Ms, rec.Model, rec.Usage = time.Since(start).Milliseconds(), model, usage
	if err != nil {
		return fail("المزود ماردّش: " + redact(err.Error()))
	}
	s, e, nw, reason, perr := genParse(text)
	if perr != nil {
		return fail(perr.Error())
	}
	if s == 0 && e == 0 {
		return fail("الموديل قال إنه مش قادر يصلحه بأمان: " + reason)
	}
	if s < lo || e > hi || s > e {
		return fail("المدى اللي الموديل حدده (" + strconv.Itoa(s) + "-" + strconv.Itoa(e) + ") بره السطور اللي اتبعتتله")
	}
	if reason == "" {
		return fail("الموديل مادّاش سبب للتغيير")
	}
	if len(nw) > 60 {
		return fail("التغيير أكبر من اللازم")
	}
	old := append([]string{}, lines[s-1:e]...) // taken from the file itself
	if strings.Join(old, "\n") == strings.Join(nw, "\n") {
		return fail("الاقتراح مابيغيرش حاجة")
	}
	for _, l := range nw {
		if strings.Contains(l, "[محجوب]") {
			return fail("الاقتراح فيه القيمة المحجوبة بدل الكود الحقيقي")
		}
	}
	p := auditPatch{ID: f.ID, Path: f.Path, Line: s, Old: old, New: nw, At: rec.At}
	if why, m := patchMatches(abs, p); !m {
		return fail(why)
	}
	p.Hash, p.Diff = patchHash(p), patchDiff(p)
	st := g.applyLoad()
	st.Patches[f.ID] = p
	delete(st.Approved, f.ID) // a candidate is never approved
	writeJSON(g.applyPath(), st)
	rec.Status, rec.Reason = "proposed", reason
	return rec
}

// auditGenerate runs one round: at most selfGenMax candidates, never an application.
func (g *Gateway) auditGenerate(rep auditReport, ids []string, limit int) (map[string]any, int) {
	if limit <= 0 || limit > selfGenMax {
		limit = selfGenMax
	}
	if selfGenFn == nil && !g.genHasProvider() {
		return map[string]any{"ok": false, "no_provider": true, "note": "مفيش مزود متاح لتوليد إصلاح: ضيف مفتاح شغال أو فعّل حساب. مفيش حاجة اتبعتت ولا اتغيرت"}, 200
	}
	dir, ok := auditResolve(g, rep.Target)
	if !ok {
		return map[string]any{"error": "مش لاقي شجرة الكود اللي التقرير اتعمل عليها"}, 404
	}
	gs, as := g.genLoad(), g.applyLoad()
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var todo []auditFinding
	sev := map[string]int{"high": 0, "medium": 1, "low": 2}
	fs := append([]auditFinding{}, rep.Findings...)
	sort.SliceStable(fs, func(i, j int) bool { return sev[fs[i].Severity] < sev[fs[j].Severity] })
	for _, f := range fs {
		if len(want) > 0 && !want[f.ID] {
			continue
		}
		if _, has := as.Patches[f.ID]; has && len(want) == 0 {
			continue // already has a diff
		}
		if _, tried := gs.Items[f.ID]; tried && len(want) == 0 {
			continue // tried before: only an explicit pick runs it again
		}
		todo = append(todo, f)
	}
	skipped := 0
	if len(todo) > limit {
		skipped = len(todo) - limit
		todo = todo[:limit]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	var out []selfGenRec
	noProv := false
	for _, f := range todo {
		r := g.genOne(ctx, dir, f)
		if r.Status == "failed" && strings.Contains(r.Reason, errNoModels.Error()) {
			noProv = true // the provider side is down: not the finding's fault, so it stays untried
			break
		}
		if prev, ok := gs.Items[f.ID]; ok {
			r.Tries = prev.Tries
		}
		r.Tries++
		gs.Items[f.ID] = r
		out = append(out, r)
	}
	writeJSON(g.genPath(), gs)
	res := map[string]any{"ok": true, "results": out, "left_for_next_round": skipped, "max_per_round": selfGenMax,
		"note": "ده مرشح بس: ماتطبقش ولا اتوافق عليه. بيتعرض زي ما هو، وانت بتوافق على الـhash، وبعدين التطبيق بفحص قبل وبعد ورجوع تلقائي"}
	if noProv {
		res["no_provider"], res["note"] = true, "مفيش موديل متاح دلوقتي لتوليد إصلاح (limits خلصت أو المزود واقع). البنود اللي ماوصلهاش الدور فضلت من غير تجربة"
	}
	return res, 200
}

func (g *Gateway) registerSelfGen(mux *http.ServeMux) {
	mux.HandleFunc("/api/selfaudit/generate", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			IDs   []string `json:"ids"`
			Limit int      `json:"limit"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		for _, id := range in.IDs {
			if !selfIDRe.MatchString(id) {
				writeErr(w, 400, "رقم اقتراح مش سليم: "+id)
				return
			}
		}
		rep := g.auditLoad()
		if rep.At == "" {
			writeErr(w, 404, "مفيش تقرير. اعمل تقرير أثر الأول")
			return
		}
		res, code := g.auditGenerate(rep, in.IDs, in.Limit)
		if code != 200 {
			writeErr(w, code, fmt.Sprint(res["error"]))
			return
		}
		jsonOut(w, res)
	})
	mux.HandleFunc("/api/selfaudit/generated", func(w http.ResponseWriter, r *http.Request) {
		st := g.genLoad()
		jsonOut(w, map[string]any{"items": st.Items})
	})
}
