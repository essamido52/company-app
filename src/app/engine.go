package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"
)

// Msg is one chat message sent to a model.
type Msg struct{ Role, Content string }

// LLM calls a model through the gateway (failover, limits, rules) and returns text and the model used.
type LLM func(ctx context.Context, model, project string, msgs []Msg) (text, usedModel string, err error)

var errNoModels = errors.New("مفيش موديل متاح دلوقتي")

// 208: لما السلم يصعّد لدور أعلى ومفيش موديل أقوى فعليًا، لازم يقولها صريح.
const noStrongerModelText = "مفيش موديل أقوى متاح دلوقتي: الدور الجديد هيشتغل بنفس الموديل. ضيف مفتاح مزود تاني عشان السلم يبقى له معنى."

// noModelsErr is errNoModels with the real cause, so the screen says which of
// the two it is: every limit used up, or nothing that can serve the request.
type noModelsErr struct{ msg string }

func (e noModelsErr) Error() string        { return e.msg }
func (e noModelsErr) Is(target error) bool { return target == errNoModels }

const (
	msgLimitsGone = "كل الموديلات المناسبة خلصت الـ limit دلوقتي. الشغل متحفوظ وهيكمل لما أقرب limit يتجدد."
	msgNoAccounts = "مفيش حساب أو موديل يقدر يخدم الطلب ده دلوقتي. ضيف مفتاح أو فعّل حساب من صفحة الموديلات والحسابات."
)

// noModelsFrom picks the real cause from the proxy's own 503 body.
//
// 156: أربع حالات مختلفة، وكل واحدة ليها نصها: limit خلص، مفيش حساب أصلاً،
// مفتاح مرفوض، أو مزود مش موصول/مردش. قبل كده «مفيش حساب» و«مزود مش موصول»
// كانوا بيتصنّفوا «limit خلص»، والنص كان بيقول للمستخدم يستنى ثانيتين.
func noModelsFrom(typ string) error {
	switch typ {
	case "all_limits_exhausted":
		return noModelsErr{msgLimitsGone}
	case "no_candidates":
		return noModelsErr{msgNoAccounts}
	}
	return noModelsErr{msgNoAccounts}
}

// chatLLM is the real LLM: it goes through the gateway's own proxy in-process.
// reqRec is one model call as it happened: the whole request text and the whole response
// text, with the model, the time and the error if there was one. It is a record of the
// past, never a claim about now. No key is ever part of it.
type reqRec struct {
	At        string `json:"at"`
	Path      string `json:"path"`
	Project   string `json:"project,omitempty"`
	Requested string `json:"requested_model,omitempty"`
	Model     string `json:"model"`
	Provider  string `json:"provider,omitempty"`
	Status    int    `json:"status"`
	Stream    bool   `json:"stream,omitempty"`
	Ms        int64  `json:"ms"`
	Request   string `json:"request"`
	Response  string `json:"response"`
	Err       string `json:"error,omitempty"`
}

// recordCallFull keeps one finished gateway call. Every path goes through Proxy, so every
// model call lands here: the engine, the app's own screens, and any outside client.
func (g *Gateway) recordCallFull(rec reqRec) {
	g.reqMu.Lock()
	g.reqLog = append([]reqRec{rec}, g.reqLog...)
	if len(g.reqLog) > 20 {
		g.reqLog = g.reqLog[:20]
	}
	g.reqMu.Unlock()
}

// recentCalls returns the last model calls, newest first.
func (g *Gateway) recentCalls() []reqRec {
	g.reqMu.Lock()
	defer g.reqMu.Unlock()
	return append([]reqRec(nil), g.reqLog...)
}

// 27: one engine step must not be able to ask for the whole model budget. The cap is
// per step, it is sent as max_tokens (the provider translators already carry it), and
// the owner can change it. It only ever applies to the engine's own calls: a request
// that comes in from outside is passed through exactly as it was written.
const (
	defaultStepMaxTokens = 4096
	minStepMaxTokens     = 256
	maxStepMaxTokens     = 32000
)

type engineCfg struct {
	MaxTokens int `json:"max_tokens"`
}

func clampStepTokens(n int) int {
	if n < minStepMaxTokens {
		return minStepMaxTokens
	}
	if n > maxStepMaxTokens {
		return maxStepMaxTokens
	}
	return n
}

// stepMaxTokens is the ceiling for one engine step: the saved value, or the default.
func (g *Gateway) stepMaxTokens() int {
	b, err := os.ReadFile(filepath.Join(g.P.Data(), "engine.json"))
	if err != nil {
		return defaultStepMaxTokens
	}
	var c engineCfg
	if json.Unmarshal(b, &c) != nil || c.MaxTokens <= 0 {
		return defaultStepMaxTokens
	}
	return clampStepTokens(c.MaxTokens)
}

func (g *Gateway) handleEngineMaxTokens(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		jsonOut(w, map[string]any{"max_tokens": g.stepMaxTokens(), "default": defaultStepMaxTokens,
			"min": minStepMaxTokens, "max": maxStepMaxTokens})
	case http.MethodPost:
		var in struct {
			MaxTokens int `json:"max_tokens"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		cfg := engineCfg{}
		if in.MaxTokens > 0 {
			cfg.MaxTokens = clampStepTokens(in.MaxTokens)
		}
		b, _ := json.Marshal(cfg)
		if err := os.WriteFile(filepath.Join(g.P.Data(), "engine.json"), b, 0o600); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		jsonOut(w, map[string]any{"ok": true, "max_tokens": g.stepMaxTokens()})
	default:
		writeErr(w, 405, "method")
	}
}

func (g *Gateway) chatLLM(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
	txt, used, via, err := g.chatLLMFull(ctx, model, project, msgs)
	// 156: اسم المزود البديل بيتسجّل في صندوق مربوط بالطلب نفسه (شايله الـcontext)،
	// مش في حالة عامة على الـGateway. قبل كده شاتين شغالين في نفس اللحظة كان ممكن
	// واحد ياخد اسم مزود التاني.
	setViaInCtx(ctx, via)
	return txt, used, err
}

// viaBox هو الصندوق اللي بيشيل اسم المزود البديل لطلب واحد. كل طلب له صندوقه،
// فمفيش أي حالة مشتركة بين الطلبات.
type viaBox struct {
	mu   sync.Mutex
	name string
}

type viaCtxKey struct{}

// withViaBox بيربط صندوق باسم الطلب ويرجّعه، عشان اللي بعت الطلب يقرا نتيجته.
func withViaBox(ctx context.Context) (context.Context, *viaBox) {
	b := &viaBox{}
	return context.WithValue(ctx, viaCtxKey{}, b), b
}

func setViaInCtx(ctx context.Context, name string) {
	b, _ := ctx.Value(viaCtxKey{}).(*viaBox)
	if b == nil {
		return
	}
	b.mu.Lock()
	b.name = name
	b.mu.Unlock()
}

// truncBox بيشيل سبب قطع الرد (finish_reason) لطلب واحد. نفس فكرة viaBox:
// كل طلب له صندوقه، فمفيش حالة مشتركة بين طلبين شغالين في نفس اللحظة.
type truncBox struct {
	mu     sync.Mutex
	reason string
}

type truncCtxKey struct{}

// withTruncBox بيربط صندوق سبب القطع بالطلب ويرجّعه.
func withTruncBox(ctx context.Context) (context.Context, *truncBox) {
	b := &truncBox{}
	return context.WithValue(ctx, truncCtxKey{}, b), b
}

func setTruncInCtx(ctx context.Context, reason string) {
	b, _ := ctx.Value(truncCtxKey{}).(*truncBox)
	if b == nil {
		return
	}
	b.mu.Lock()
	b.reason = strings.TrimSpace(reason)
	b.mu.Unlock()
}

// truncOf بيقرا سبب القطع: فاضي معناها الرد كامل.
func truncOf(b *truncBox) string {
	if b == nil {
		return ""
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.reason
}

// cutReason بيحوّل finish_reason لسبب قطع مفهوم، وفاضي لو الرد كامل.
func cutReason(fr string) string {
	switch strings.ToLower(strings.TrimSpace(fr)) {
	case "", "stop", "end_turn", "eos":
		return ""
	default:
		return fr
	}
}

// viaOf بيقرا اسم المزود البديل من صندوق الطلب، وفاضي لو مفيش فشل لمزود المستخدم.
func viaOf(b *viaBox) string {
	if b == nil {
		return ""
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.name
}

// chatLLMFull: نفس chatLLM، وبترجّع كمان اسم المزود البديل لما مزود المستخدم
// يفشل ومزود تاني يرد (154). باقي المسارات بتستخدم chatLLM وتتجاهل التفصيلة.
func (g *Gateway) chatLLMFull(ctx context.Context, model, project string, msgs []Msg) (string, string, string, error) {
	var ms []map[string]string
	for _, m := range msgs {
		ms = append(ms, map[string]string{"role": m.Role, "content": m.Content})
	}
	body := map[string]any{"model": model, "messages": ms}
	if mt := g.stepMaxTokens(); mt > 0 {
		body["max_tokens"] = mt
	}
	b, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "http://127.0.0.1/v1/chat/completions", bytes.NewReader(b)).WithContext(ctx)
	if project != "" {
		req.Header.Set("X-Project", project)
	}
	rec := httptest.NewRecorder()
	g.Proxy(rec, req)
	if rec.Code == 503 {
		// only a real budget stop is "no models". A rejected key or a broken
		// provider is an error the run has to show, not a wait for a reset.
		var e struct {
			Error struct {
				Message string `json:"message"`
				Type    string `json:"type"`
			} `json:"error"`
		}
		if json.Unmarshal(rec.Body.Bytes(), &e) == nil {
			if e.Error.Type == "all_attempts_failed" || e.Error.Type == "no_candidates" {
				// النص الجاهز من الراوتر فيه السبب والخطوة الصح، فما نستبدلوش
				return "", "", "", errors.New(e.Error.Message)
			}
			return "", "", "", noModelsFrom(e.Error.Type)
		}
		return "", "", "", errNoModels
	}
	if rec.Code == 429 {
		// the per-project budget (not a provider limit): show its own sentence
		// instead of wrapping it in the raw proxy JSON
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(rec.Body.Bytes(), &e) == nil && strings.TrimSpace(e.Error.Message) != "" {
			return "", "", "", errors.New(e.Error.Message)
		}
	}
	if rec.Code != 200 {
		return "", "", "", fmt.Errorf("الموديلات رجّعت خطأ %d: %s", rec.Code, strings.TrimSpace(rec.Body.String()))
	}
	var out struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Choices) == 0 {
		return "", "", "", errors.New("رد الموديل مش مفهوم")
	}
	// z273: سبب القطع من المزود نفسه. اللي طلب الرد بيقراه من صندوقه.
	setTruncInCtx(ctx, cutReason(out.Choices[0].FinishReason))
	via := strings.TrimSpace(rec.Header().Get("X-Gateway-Provider"))
	from := strings.TrimSpace(rec.Header().Get("X-Zaynox-Fallback-From"))
	if from == "" {
		via = ""
	}
	return out.Choices[0].Message.Content, out.Model, via, nil
}

type Event struct {
	ID    int64  `json:"id"`
	TS    string `json:"ts"`
	Kind  string `json:"kind"` // info step write gate review error limit done blocked
	Role  string `json:"role"`
	Model string `json:"model"`
	Item  int    `json:"item"`
	Text  string `json:"text"`
}

// Snapshot returns the current state of every run, for the dashboard.
func (e *Engine) Snapshot() []RunState {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []RunState
	for _, r := range e.runs {
		r.mu.Lock()
		out = append(out, r.st)
		r.mu.Unlock()
	}
	return out
}

type RunState struct {
	Project string `json:"project"`
	Status  string `json:"status"` // running paused waiting blocked done stopped idle
	Item    int    `json:"item"`
	Text    string `json:"text"`
	Attempt int    `json:"attempt"`
	Role    string `json:"role"`
	Model   string `json:"model"`
	Updated string `json:"updated"`
}

type Run struct {
	mu       sync.Mutex
	st       RunState
	cancel   context.CancelFunc
	pause    bool
	eng      *Engine
	lastMove time.Time // last set() call, for the stuck-run guard in BusyForUpdate
}

type Engine struct {
	callMu    sync.Mutex
	callCount map[string]int // per-project model call counter, for the visible progress line
	baseMu    sync.Mutex
	runBase   map[string]map[string]string // run-level conflict baseline: an owner edit between items is caught
	g         *Gateway
	llm       LLM
	realLLM   bool // true when llm is the gateway's own chat path: only then is a missing provider key a blocker
	mu        sync.Mutex
	runs      map[string]*Run
	Retry     time.Duration // wait when no model is available
	MaxTry    int
	Gates     func(dir string) ([]GateResult, error)
	// SelfReview is the self-review pass that runs after an item is accepted.
	// Nil means the real one (g.selfReviewRun); tests replace it to watch the call.
	SelfReview func(target, dir string) ([]selfProposal, int, error)
	MinPass    int
	// loops counts the running project loops, so teardown can wait for them.
	loops sync.WaitGroup
	// last is the newest state of every project's run, kept on disk so a crash or a
	// restart can continue without anyone pressing Start. resumed holds what the
	// automatic resume at start-up found.
	runsMu  sync.Mutex
	last    map[string]RunState
	resumed map[string]RunState
	// ItemBeat: الفاصل بين نبضات «النقطة لسه شغالة» (صفر = دقيقة).
	ItemBeat time.Duration

	// 185: المسارات اللي البرنامج نفسه كتبها، عشان حارس التعارض يفرّق بين كتابتنا
	// وتغيير من عملية تانية.
	ownMu     sync.Mutex
	ownWrites map[string]map[string]bool
}

func (g *Gateway) engine() *Engine {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.Eng == nil {
		g.Eng = &Engine{g: g, llm: g.chatLLM, realLLM: true, runs: map[string]*Run{}, Retry: 60 * time.Second, MaxTry: 5, Gates: RunGates, MinPass: 3}
	}
	return g.Eng
}

func (e *Engine) projDir(p string) string { return filepath.Join(e.g.P.Root, "projects", p) }

func (e *Engine) emit(project, kind, role, model string, item int, text string) {
	if !e.g.Mem.ready() {
		// 169: Mem موجود وقاعدته مش مفتوحة كان بيعمل panic هنا من goroutine البناء
		// التلقائي، فالبرنامج كله بيقع. الحدث بيضيع بدل ما البرنامج يقع.
		return
	}
	e.g.Mem.DB.Exec(`INSERT INTO events(project,ts,kind,role,model,item,text) VALUES(?,?,?,?,?,?,?)`, project, time.Now().Format(time.RFC3339), kind, role, model, item, text)
}

func (e *Engine) Events(project string, after int64, limit int) ([]Event, error) {
	if !e.g.Mem.ready() {
		return []Event{}, nil
	}
	rows, err := e.g.Mem.DB.Query(`SELECT id,ts,kind,role,model,item,text FROM events WHERE project=? AND id>? ORDER BY id LIMIT ?`, project, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var ev Event
		var kind, role, model, text *string
		var item *int
		if err := rows.Scan(&ev.ID, &ev.TS, &kind, &role, &model, &item, &text); err != nil {
			return nil, err
		}
		ev.Kind, ev.Role, ev.Model, ev.Text = deref(kind), deref(role), deref(model), deref(text)
		if item != nil {
			ev.Item = *item
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (e *Engine) State(project string) RunState {
	e.mu.Lock()
	r := e.runs[project]
	e.mu.Unlock()
	if r == nil {
		return RunState{Project: project, Status: "idle"}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.st
}

// Busy reports whether any project is running right now (an update restart would interrupt it).
// BusyForUpdate reports whether a run is actively writing files right now. It is the
// only state that must hold back an update restart: a run waiting for models, paused,
// blocked or done is idle and must never block updates forever.
func (e *Engine) BusyForUpdate() bool {
	e.mu.Lock()
	rs := make([]*Run, 0, len(e.runs))
	for _, r := range e.runs {
		rs = append(rs, r)
	}
	e.mu.Unlock()
	for _, r := range rs {
		r.mu.Lock()
		s, moved := r.st.Status, r.lastMove
		r.mu.Unlock()
		if s != "running" {
			continue
		}
		// self-heal: a run that has not moved for 6 hours is stuck, not working;
		// it must not hold back updates forever (the zero-click rule wins).
		if !moved.IsZero() && time.Since(moved) > 6*time.Hour {
			continue
		}
		return true
	}
	return false
}

func (e *Engine) Busy() bool {
	e.mu.Lock()
	rs := make([]*Run, 0, len(e.runs))
	for _, r := range e.runs {
		rs = append(rs, r)
	}
	e.mu.Unlock()
	for _, r := range rs {
		r.mu.Lock()
		s := r.st.Status
		r.mu.Unlock()
		if s == "running" || s == "waiting" {
			return true
		}
	}
	return false
}

func (r *Run) set(f func(s *RunState)) {
	r.mu.Lock()
	f(&r.st)
	r.st.Updated = time.Now().Format("15:04:05")
	r.lastMove = time.Now()
	st := r.st
	r.mu.Unlock()
	if r.eng != nil {
		r.eng.saveRun(st)
	}
}

// ---------------------------------------------------------------- files from model output

// 197: علامة النهاية بتتقري لوحدها في أول السطر، وأي حاجة بعدها على نفس السطر
// بتتقص. كان الموديل بيلزقها بالكلام: «=== END===assistant to=final» فالسطر ده
// كان بيتكتب جوه الملف ويطلع SyntaxError.
var fileBlockRe = regexp.MustCompile(`(?s)=== FILE: *(.+?) *===\r?\n(.*?)\r?\n[ \t]*=== END[^\n]*`)

type fileOut struct{ Path, Content string }

func parseFiles(s string) []fileOut {
	var out []fileOut
	for _, m := range fileBlockRe.FindAllStringSubmatch(s, -1) {
		c := m[2]
		lines := strings.Split(c, "\n")
		if len(lines) >= 2 && strings.HasPrefix(strings.TrimSpace(lines[0]), "```") && strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "```") {
			c = strings.Join(lines[1:len(lines)-1], "\n")
		}
		out = append(out, fileOut{strings.TrimSpace(strings.Trim(m[1], "`")), c + "\n"})
	}
	return out
}

// ---------------------------------------------------------------- the run loop

const builderSystem = `أنت مهندس بناء في شركة برمجيات. بتاخد نقطة واحدة من الخطة وبتنفذها كاملة بكود حقيقي.
رد بملفات كاملة بالشكل ده بالظبط (ملف كامل، مش جزء)، ومفيش كلام برا الملفات:
=== FILE: مسار/الملف.ext ===
المحتوى الكامل
=== END ===
اكتب اختبارات حقيقية للميزة لو النقطة ليها منطق. المسارات نسبية جوه المشروع.
قواعد الاختبارات والاستيراد:
- جدول الاختبار (table-driven) بيتوقع نجاح لكل حالاته. الحالات اللي المفروض تفشل (حالة خطأ، رد غلط، مدخل بايظ) تتحط في تست منفصل بيتأكد إن الفشل حصل فعلًا، مش في نفس الجدول. جدول فيه حالة متوقعة تفشل بيفشّل الاختبار نفسه.
- الحالات السلبية: دالة التحقق ترجّع error، والتست بيتأكد إن الـerror مش nil. ممنوع t.Errorf أو t.Fatalf جوه الحالة السلبية، لأنها بتفشّل go test بدل ما تثبت إن التحقق شغال.
- الاختبار بيستدعي المعالج الحقيقي اللي main.go بيسجّله، ومابيعرّفش نسخة منه جوه التست. تست على نسخة معادة التعريف بينجح حتى لو المعالج الحقيقي بايظ. أسماء الدوال الحقيقية مكتوبة في البرومبت: استدعيها بالنص.
- مثال النمط الصح في Go (تحقق بيرجع error، والتست بيتأكد إنه مش nil عند القيمة الغلط):
func checkStatus(got, want int) error {
    if got != want { return fmt.Errorf("status = %d, want %d", got, want) }
    return nil
}
func TestHealthHandlerRejectsUnexpectedStatus(t *testing.T) {
    if err := checkStatus(503, 200); err == nil {
        t.Fatal("التحقق مارجّعش error على قيمة غلط")
    }
}
- مشروع Node: ملف السيرفر يصدّر createServer (أو دالة بترجّع السيرفر) وميعملش listen على مستوى الملف. الـlisten يبقى في if (require.main === module) أو في نقطة التشغيل، لأن listen وقت الاستيراد بيفشل التست بـ«already started» أو EADDRINUSE.
- استورد من مسار الملف اللي موجود فعلًا في المشروع، من المسارات المكتوبة في البرومبت، وماتخترعش مسار. لو الملف src/server.js والتست في test/، الاستيراد require('../src/server.js')، مش require('../server').
البرنامج هو اللي بيشغّل البناء والاختبارات بعد ردك. متكتبش ملف نتايج أو سجل تشغيل من عندك، ومتقولش إنك مش قادر تشغّل حاجة.`

const reviewerSystem = `أنت مراجع مستقل. بتتأكد إن الكود فعلا بينفذ النقطة ومعيار القبول من المواصفات، من غير TODO ولا محاكاة ولا قيم وهمية، والمنطق صح.
أول سطر في ردك لازم يكون VERDICT: PASS أو VERDICT: FAIL. لو FAIL اكتب بعده الأخطاء بالتحديد (ملف وسبب).
قاعدة الحكم: بتحكم على السلوك مش على الأسلوب.
- الاختبار لازم يثبت إنه بيكشف الغلط: شغّله بقيمة متوقعة غلط (أو الحالة اللي بتعمل كده) وتأكد إنه بيفشل فعلًا. أي طريقة توصل لكده مقبولة.
- ممنوع تطلب اسم دالة معيّن أو أسلوب تنفيذ معيّن (اسم معالج بالذات، framework معيّن، testing.T يدوي، شكل معيّن للاستيراد، إنشاء معالج مصطنع). لو الكود بيعمل اللي النقطة طلبته بطريقة تانية صح، ده PASS.
- الرفض لازم سببه سلوك ناقص أو نتيجة غلط، مش تفضيل في طريقة الكتابة.
- في الحالات السلبية: المطلوب إن التحقق يرجّع error والتست يتأكد إنه مش nil. لو التست بينادي دالة تأكيد بتستخدم t.Errorf على قيم مش متوقعة، فده بيفشّل go test نفسه، وده رفض سلوكي صح.
- التست لازم يستدعي المعالج أو الدالة الحقيقية اللي الكود بيسجّلها، مش نسخة معادة التعريف جوه التست.
قاعدة مهمة: لو المواصفات سايبة قرار مفتوح (إصدار لغة، اسم موديول أو حزمة، منفذ، اسم ملف) والكود اختار قيمة افتراضية معقولة، ده مش سبب فشل. اكتب سطر NOTES: افتراضي: <القيمة> — المواصفات ماسيبتوش، وكمّل بـVERDICT: PASS. الفشل هو تناقض أو نقص بيمنع التشغيل، مش اختيار افتراضي في حاجة المواصفات ماحسمتهاش.`

// 198: سبب رفض المراجع بيتنقل للمحاولة الجاية بنصه الكامل، زي فشل go test بالظبط.
func reviewerRejectFeedback(rv string) string { return "المراجع رفض:\n" + rv }

// 204: نص الرفض الفاضي. البند اللي بيوقف نقطة لازم يقول سبب حقيقي، مش «رفض:» وبس.
const reviewerNoReasonText = "المراجع رجّع رفض بدون سبب"

// reviewerSaysNothing: الرد كله verdict وبس، من غير أي سبب مكتوب.
func reviewerSaysNothing(rv string) bool {
	lines := strings.Split(strings.TrimSpace(rv), "\n")
	if len(lines) == 0 {
		return true
	}
	head := strings.ToUpper(strings.TrimSpace(lines[0]))
	if !strings.HasPrefix(head, "VERDICT:") {
		return strings.TrimSpace(rv) == ""
	}
	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(head, "VERDICT: PASS"), "VERDICT: FAIL"))
	rest += strings.Join(lines[1:], " ")
	rest = strings.TrimSpace(strings.Trim(rest, ":-— .،"))
	return len([]rune(rest)) < 8
}

// finalReport is the single line the owner reads at the end of a run, built from what the
// database recorded: accepted = passed the gates, failed = gave up after MaxTry.
func (e *Engine) finalReport(project string) string {
	if !e.g.Mem.ready() {
		return "خلصنا."
	}
	var nPass, nFail int
	e.g.Mem.DB.QueryRow(`SELECT count(*) FROM plan_items WHERE project=? AND status IN ('accepted','done')`, project).Scan(&nPass)
	e.g.Mem.DB.QueryRow(`SELECT count(*) FROM plan_items WHERE project=? AND status='failed'`, project).Scan(&nFail)
	switch {
	case nFail > 0:
		var names []string
		if rows, err := e.g.Mem.DB.Query(`SELECT num, text FROM plan_items WHERE project=? AND status='failed' ORDER BY num`, project); err == nil {
			for rows.Next() {
				var n int
				var t string
				if rows.Scan(&n, &t) == nil {
					names = append(names, fmt.Sprintf("%d) %s", n, trunc(t, 70)))
				}
			}
			rows.Close()
		}
		return fmt.Sprintf("خلصنا: %d نقطة عدّت و%d فشلت. اللي فشل: %s", nPass, nFail, strings.Join(names, " · "))
	case nPass > 0:
		return fmt.Sprintf("خلصنا: كل النقط (%d) عدّت بعد نجاح الفحوصات.", nPass)
	default:
		return "خلصنا: الخطة مفيهاش نقط."
	}
}

// contextBudget is how many characters of project files go into a prompt. The free model
// documents a 16,000 character prompt, so with no key the budget stays well under it.
func (e *Engine) contextBudget() int {
	if e.g.hasAnyKey() {
		return 60000
	}
	return 8000
}

func (e *Engine) readProjectContext(dir string, max int) string {
	var files []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if d != nil && scLinkType(d.Type()) { // never read through a symlink or junction
			return nil
		}
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if n := d.Name(); n == ".git" || n == "node_modules" || n == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(files)
	var b strings.Builder
	b.WriteString("ملفات المشروع الحالية:\n")
	for _, f := range files {
		b.WriteString("- " + f + "\n")
	}
	used := 0
	for _, f := range files {
		if f == "SPEC.md" || f == "rules.md" || strings.HasSuffix(f, ".zst") {
			continue
		}
		bs, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil || len(bs) > 30000 || bytes.IndexByte(bs, 0) >= 0 {
			continue
		}
		if used+len(bs) > max {
			// The file does not fit whole: still give the model its skeleton
			// (top-level lines and signatures) so it knows the file exists and what it exports.
			if sk := skeleton(f, string(bs)); sk != "" && used+len(sk) <= max {
				used += len(sk)
				b.WriteString(sk)
			}
			continue
		}
		used += len(bs)
		b.WriteString("\n=== FILE: " + f + " ===\n" + string(bs) + "\n=== END ===\n")
	}
	return b.String()
}

var sigRe = regexp.MustCompile(`^(?:export\s+)?(?:async\s+)?(?:func|def|class|function|const|let|var|type|interface|struct|impl|fn|pub|module\.exports|import|from|require|package)\b`)

// skeleton renders a code file as its file header, top-level lines and function signatures only.
func skeleton(name, src string) string {
	ls := strings.Split(src, "\n")
	var out []string
	depth := 0
	for i, l := range ls {
		trim := strings.TrimSpace(l)
		indent := len(l) - len(strings.TrimLeft(l, " \t"))
		keep := trim != "" && (indent == 0 || sigRe.MatchString(trim) || strings.HasPrefix(trim, "//") && indent == 0)
		if strings.HasSuffix(name, ".py") {
			keep = trim != "" && indent <= 4 && (indent == 0 || sigRe.MatchString(trim))
		}
		if keep {
			out = append(out, l)
		}
		depth += strings.Count(l, "{") - strings.Count(l, "}")
		_ = i
	}
	s := strings.Join(out, "\n")
	if len(s) > 2500 {
		s = s[:2500]
	}
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return "\n=== FILE: " + name + " (هيكل بس، الملف كبير) ===\n" + s + "\n=== END ===\n"
}

func (e *Engine) Start(project string) error {
	e.baseMu.Lock()
	delete(e.runBase, project) // a new run takes a fresh baseline
	e.baseMu.Unlock()
	if e.g.Mem == nil {
		return errors.New("الذاكرة مش شغالة")
	}
	dir := e.projDir(project)
	// the whole chain in one answer: key, spec, approval, plan, writable folder. A first
	// run must never stop on a single bare line and leave the rest to be discovered.
	if steps, ready := e.g.runPreflight(project); !ready {
		if !e.realLLM { // a replaced model path (tests) needs no provider key
			kept := steps[:0]
			for _, st := range steps {
				if st.Key != "key" {
					kept = append(kept, st)
				}
			}
			steps = kept
		}
		if msg := preflightSummary(steps); msg != "" {
			return errors.New(msg)
		}
	}
	spec, err := os.ReadFile(filepath.Join(dir, "SPEC.md"))
	if err != nil {
		return errors.New("مفيش مواصفات للمشروع ده لسه")
	}
	next, err := e.g.Mem.NextItems(project, 1)
	if err != nil {
		return err
	}
	if len(next) == 0 {
		return errors.New(planEmptyReason(e.g.Mem, project))
	}
	e.mu.Lock()
	if r := e.runs[project]; r != nil && (r.st.Status == "running" || r.st.Status == "waiting" || r.st.Status == "paused") {
		e.mu.Unlock()
		return errors.New("المشروع ده شغال بالفعل")
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: project, Status: "running"}}
	e.runs[project] = r
	e.mu.Unlock()
	GitInit(dir)
	// a "start" event marks where a real run begins, so the UI can tell old
	// persisted events (which looked like live state) from the current run
	e.emit(project, "start", "النظام", "", 0, "بدأ تشغيل حقيقي جديد")
	e.loops.Add(1)
	go func() {
		defer e.loops.Done()
		e.loopSafe(ctx, r, project, string(spec))
	}()
	return nil
}

func (e *Engine) Pause(project string, on bool) {
	e.mu.Lock()
	r := e.runs[project]
	e.mu.Unlock()
	if r != nil {
		r.mu.Lock()
		r.pause = on
		r.mu.Unlock()
		e.emit(project, "info", "النظام", "", 0, map[bool]string{true: "وقف مؤقت بطلبك", false: "كمّلنا"}[on])
	}
}

func (e *Engine) Stop(project string) {
	e.mu.Lock()
	r := e.runs[project]
	e.mu.Unlock()
	if r != nil {
		r.cancel()
	}
}

func (e *Engine) StopAll() {
	e.mu.Lock()
	var rs []*Run
	for _, r := range e.runs {
		rs = append(rs, r)
	}
	e.mu.Unlock()
	for _, r := range rs {
		if r != nil && r.cancel != nil {
			r.cancel()
		}
	}
}

func (r *Run) waitIfPaused(ctx context.Context) bool {
	for {
		r.mu.Lock()
		p := r.pause
		r.mu.Unlock()
		if !p {
			return ctx.Err() == nil
		}
		r.set(func(s *RunState) { s.Status = "paused" })
		select {
		case <-ctx.Done():
			return false
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// runsPath is where the newest state of every run is kept across a crash or a restart.
func (e *Engine) runsPath() string { return filepath.Join(e.g.P.Data(), "runs.json") }

// saveRun stores one state change. It is the state as of its own Updated time, never a
// claim that the run is alive now.
func (e *Engine) saveRun(st RunState) {
	if e == nil || e.g == nil || st.Project == "" {
		return
	}
	e.runsMu.Lock()
	if e.last == nil {
		e.last = map[string]RunState{}
	}
	e.last[st.Project] = st
	cp := map[string]RunState{}
	for k, v := range e.last {
		cp[k] = v
	}
	e.runsMu.Unlock()
	writeJSON(e.runsPath(), cp)
}

// ResumedInfo reports what the automatic resume at start-up picked up for a project.
func (e *Engine) ResumedInfo(project string) (RunState, bool) {
	e.runsMu.Lock()
	defer e.runsMu.Unlock()
	st, ok := e.resumed[project]
	return st, ok
}

// ResumePending continues every run that was live when the process died, without anyone
// pressing Start. A run the owner stopped, or one that is blocked waiting for a decision,
// is never restarted by itself. A run that was paused comes back paused.
func (e *Engine) ResumePending() []string {
	var saved map[string]RunState
	if readJSON(e.runsPath(), &saved) != nil || len(saved) == 0 {
		return nil
	}
	var out []string
	for project, was := range saved {
		switch was.Status {
		case "running", "waiting", "paused":
		default:
			continue // stopped, blocked, done or idle: not ours to restart
		}
		if err := e.resumeRun(project, was); err != nil {
			e.emit(project, "info", "النظام", "", was.Item, "التشغيل اللي كان شغال مكمّلش لوحده: "+err.Error()+" (تقدر تضغط Start)")
			continue
		}
		e.runsMu.Lock()
		if e.resumed == nil {
			e.resumed = map[string]RunState{}
		}
		e.resumed[project] = was
		e.runsMu.Unlock()
		out = append(out, project)
	}
	sort.Strings(out)
	return out
}

func (e *Engine) resumeRun(project string, was RunState) error {
	if e.g.Mem == nil {
		return errors.New("الذاكرة مش شغالة")
	}
	dir := e.projDir(project)
	spec, err := os.ReadFile(filepath.Join(dir, "SPEC.md"))
	if err != nil {
		return errors.New("مفيش مواصفات للمشروع")
	}
	if !specApproved(dir, spec) {
		return errors.New("المواصفات مش متوافق عليها")
	}
	next, err := e.g.Mem.NextItems(project, 1)
	if err != nil {
		return err
	}
	if len(next) == 0 {
		return errors.New("كل نقاط الخطة اتقبلت")
	}
	e.mu.Lock()
	if r := e.runs[project]; r != nil {
		r.mu.Lock()
		live := r.st.Status == "running" || r.st.Status == "waiting" || r.st.Status == "paused"
		r.mu.Unlock()
		if live {
			e.mu.Unlock()
			return errors.New("شغال بالفعل")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: project, Status: "running", Item: next[0].Num, Text: next[0].Text}}
	if was.Status == "paused" { // the owner had paused it: it comes back paused
		r.pause = true
		r.st.Status = "paused"
	}
	e.runs[project] = r
	e.mu.Unlock()
	GitInit(dir)
	e.emit(project, "start", "النظام", "", next[0].Num, fmt.Sprintf("كمّلنا لوحدنا بعد إعادة التشغيل من غير ما تضغط Start: كان شغال على النقطة %d (آخر حالة %s الساعة %s)", was.Item, was.Status, was.Updated))
	e.loops.Add(1)
	go func() {
		defer e.loops.Done()
		e.loopSafe(ctx, r, project, string(spec))
	}()
	return nil
}

// call asks a model; when no model is available the run waits (never drops to weak ones: the gateway decides).
// nextCall counts the model calls of one project, for the visible progress line.
func (e *Engine) nextCall(project string) int {
	e.callMu.Lock()
	defer e.callMu.Unlock()
	if e.callCount == nil {
		e.callCount = map[string]int{}
	}
	e.callCount[project]++
	return e.callCount[project]
}

func (e *Engine) call(ctx context.Context, r *Run, project, role, hint string, item int, msgs []Msg) (string, error) {
	for {
		if !r.waitIfPaused(ctx) {
			return "", ctx.Err()
		}
		r.set(func(s *RunState) {
			if s.Status != "paused" {
				s.Status = "running"
			}
			s.Role = role
		})
		if !e.g.hasAnyKey() {
			// the free model waits 45 s between calls: say so, so a waiting screen never
			// looks like a frozen program
			n := e.nextCall(project)
			e.emit(project, "info", role, "", item, fmt.Sprintf("نداء %d للموديل المجاني — طلب كل 45 ثانية، 100 طلب في اليوم", n))
			if n == 1 {
				e.emit(project, "info", role, "", item, "الموديل المجاني: طلب كل 45 ثانية، 100 طلب في اليوم — البناء ممكن ياخد وقت.")
			}
		}
		txt, model, err := e.llm(ctx, hint, project, msgs)
		if err == nil {
			r.set(func(s *RunState) { s.Model = model })
			return txt, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if errors.Is(err, errNoModels) {
			r.set(func(s *RunState) { s.Status = "waiting" })
			e.emit(project, "limit", role, "", item, "كل الموديلات اللي تقدر تشتغل بدور «"+role+"» وصلت حدها ("+hint+"). مفيش موديل أضعف هيتستخدم بدالك، والشغل واقف ومحفوظ وهيكمل لوحده لما الحد يتجدد (بحاول كل "+e.Retry.String()+").")
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(e.Retry):
			}
			continue
		}
		return "", err
	}
}

func summarize(rs []GateResult) (failed []string, text string) {
	var b strings.Builder
	for _, g := range rs {
		if g.Applicable && !g.Passed {
			failed = append(failed, g.ID)
			b.WriteString("فحص فشل: " + g.Name + "\n")
			for i, f := range g.Findings {
				if i >= 8 {
					break
				}
				b.WriteString(fmt.Sprintf("  - %v\n", f))
			}
			if g.Note != "" {
				b.WriteString("  " + g.Note + "\n")
			}
		}
	}
	return failed, b.String()
}

// loopSafe: أي panic جوه اللوب بيتكتب في data/crash.log، والتشغيل بيتقفل على
// failed بدل ما يفضل «شغال» والعملية كلها تقع.
// refreshFingerprint updates the conflict baseline for one path from disk. 189: every
// change the program makes itself (write, gofmt, cleanup, rollback) goes through here,
// so the guard never reads our own change as an outside edit.
func (e *Engine) refreshFingerprint(project, dir, rel string) {
	full, err := safeJoin(dir, rel)
	if err != nil {
		return
	}
	fp := fileFingerprint(full)
	e.baseMu.Lock()
	base := e.runBase[project]
	if base != nil {
		if fp != "" {
			base[rel] = fp
		} else {
			delete(base, rel)
		}
	}
	e.baseMu.Unlock()
	e.ownMu.Lock()
	if fp != "" {
		if e.ownWrites == nil {
			e.ownWrites = map[string]map[string]bool{}
		}
		if e.ownWrites[project] == nil {
			e.ownWrites[project] = map[string]bool{}
		}
		e.ownWrites[project][rel] = true
	}
	e.ownMu.Unlock()
}

func (e *Engine) loopSafe(ctx context.Context, r *Run, project, spec string) {
	defer func() {
		if rec := recover(); rec != nil {
			e.g.CrashLog("engine-loop", project, rec, debug.Stack())
			// z258: السطر بيتكتب الأول، والحالة بعده.
			e.emit(project, "error", "النظام", "", 0, "التشغيل اتقطع بسبب خطأ داخلي — التفاصيل في data/crash.log")
			r.set(func(s *RunState) {
				s.Status = "failed"
				s.Text = "التشغيل اتقطع بسبب خطأ داخلي — التفاصيل في data/crash.log"
			})
		}
	}()
	e.loop(ctx, r, project, spec)
}

func (e *Engine) loop(ctx context.Context, r *Run, project, spec string) {
	dir := e.projDir(project)
	defer func() {
		if ctx.Err() != nil {
			// z258: السطر اللي المستخدم بيقراه بيتكتب الأول، والحالة بعده. قبل كده
			// كانت الحالة «واقف» توصل قبل السطر، فيبان وقفة من غير سبب.
			e.emit(project, "info", "النظام", "", 0, "الشغل وقف. كل حاجة محفوظة وتقدر تكمّل من نفس النقطة.")
			r.set(func(s *RunState) { s.Status = "stopped" })
		}
	}()
	for {
		if !r.waitIfPaused(ctx) {
			return
		}
		if e.g.nightPaused() { // night mode: outside the window we wait, inside we resume
			e.emit(project, "info", "النظام", "", 0, "وضع الليل: مستني نافذة التشغيل، والشغل محفوظ وهيكمل لوحده.")
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Minute):
				continue
			}
		}
		items, err := e.g.Mem.NextItems(project, 1)
		if err != nil {
			r.set(func(s *RunState) { s.Status = "blocked" })
			e.emit(project, "error", "النظام", "", 0, "خطأ في الذاكرة: "+err.Error())
			return
		}
		if len(items) == 0 {
			// 177: الفحوصات الكاملة (بناء + اختبارات + تكامل) على المشروع كله هنا،
			// مش على كل نقطة. التشغيل بيفضل «خلص» لأن النقط خلصت (ز١٣١)، لكن لو فحص
			// فشل الحالة بتقولها في نصها وفي سطر خطأ صريح، مش بتسكت.
			unv, ferr := e.finalChecks(project, dir)
			if len(unv) > 0 {
				// 188: الرسالة اللي فيها اسم الأداة والرابط بتظهر في الشاشة والتقرير،
				// مش في اللوج بس.
				msg := "فيه فحص غير متحقق: " + strings.Join(unv, "؛ ")
				// z258: السطر الأول، والحالة بعده.
				e.emit(project, "info", "الفحوصات", "", 0, msg)
				r.set(func(s *RunState) { s.Status = "done"; s.Text = msg })
			}
			if ferr != nil {
				msg := "النقط خلصت، لكن الفحص النهائي على المشروع فشل: " + ferr.Error()
				e.emit(project, "error", "الفحوصات", "", 0, msg)
				e.emit(project, "done", "النظام", "", 0, e.finalReport(project))
				r.set(func(s *RunState) { s.Status = "done"; s.Text = msg })
				e.g.fireDoneWebhook(project)
				return
			}
			// one line, from the recorded state only: a passed item is 'accepted' (only the
			// gates can set it), a failed one is 'failed'. Never a second, contradicting line.
			// z258: التقرير بيتكتب **قبل** ما الحالة تبقى «خلص»، عشان محدش يشوف «خلص»
			// ولسه مفيش تقرير — الفرق كان بيبان على الأجهزة البطيئة.
			e.emit(project, "done", "النظام", "", 0, e.finalReport(project))
			r.set(func(s *RunState) { s.Status = "done"; s.Text = "" })
			e.g.fireDoneWebhook(project)
			e.g.autoBuildStep(project)
			return
		}
		it := items[0]
		r.set(func(s *RunState) { s.Item, s.Text, s.Attempt = it.Num, it.Text, 0 })
		e.emit(project, "step", "المدير", "", it.Num, "بدأنا النقطة "+fmt.Sprint(it.Num)+": "+it.Text)
		ok := e.workItem(ctx, r, project, dir, spec, it)
		if ctx.Err() != nil {
			return
		}
		if !ok {
			// a failed item is recorded and the run keeps going. A run that stops in the
			// middle and waits for a decision reads to the owner as a program that hangs.
			if e.g.Mem.ready() {
				e.g.Mem.DB.Exec(`UPDATE plan_items SET status='failed', updated=? WHERE project=? AND num=?`, now(), project, it.Num)
			}
			e.emit(project, "error", "المدير", "", it.Num, "النقطة "+fmt.Sprint(it.Num)+" فشلت بعد "+fmt.Sprint(e.MaxTry)+" محاولات. سجّلناها فاشلة وبنكمّل باقي النقط.")
			continue
		}
	}
}

// itemHeartbeat: سطر كل دقيقة وهو شغال على نقطة، عشان «شغالة» متبقاش صامتة.
func (e *Engine) itemHeartbeat(project string, num int, stop <-chan struct{}) {
	every := e.ItemBeat
	if every <= 0 {
		every = time.Minute
	}
	t := time.NewTicker(every)
	defer t.Stop()
	started := time.Now()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			e.emit(project, "info", "النظام", "", num,
				fmt.Sprintf("النقطة %d لسه شغالة (استنينا %d ثانية، من حد أقصى %d محاولات)",
					num, int(time.Since(started).Seconds()), e.MaxTry))
		}
	}
}

// stepPrompt: نص الخطوة الواحدة اللي بيتحط في البرومبت.
// z239: اتفرز من workItem عشان يتفحص لوحده. اللي بيتحط في البرومبت (المواصفات،
// قواعد المشروع، سياق الملفات، وقرارات المشروع اللي اتاخدت قبل كده) حاجة لازم
// يكون عليها تست، مش تعبير مدفون جوه حلقة المحاولات.
func (e *Engine) stepPrompt(project, spec, dir string, it PlanItem, resumeHint string) string {
	prompt := toolsLine() + "\nالمواصفات:\n" + spec + "\n\n" + e.rulesContext(dir) +
		e.readProjectContext(dir, e.contextBudget()) + e.g.designContext() +
		projectPathHint(dir) + projectFuncHint(dir) + e.g.decisionsContext(project, 8) +
		"\nالنقطة " + fmt.Sprint(it.Num) + " (" + it.Phase + " / " + it.Step + "):\n" + it.Text + resumeHint
	if tp := e.g.mcpToolsPrompt(); tp != "" {
		prompt += "\n\n" + tp
	}
	if tp := e.g.teamPrompt(project); tp != "" {
		prompt += "\n\n" + tp
	}
	return prompt
}

func (e *Engine) workItem(ctx context.Context, r *Run, project, dir, spec string, it PlanItem) bool {
	var feedback, lastSig string
	same := 0
	var firstFail []GateResult
	var hist []stuckStep
	// Baseline for the conflict check: what the project looked like when this item
	// started. A file changed on disk after this point is not overwritten blindly.
	// One baseline for the whole run, not per item: an edit the owner makes while the
	// run is between items must still be caught, not adopted as the new truth.
	e.baseMu.Lock()
	if e.runBase == nil {
		e.runBase = map[string]map[string]string{}
	}
	base := e.runBase[project]
	if base == nil {
		base = conflictSnapshot(dir)
		e.runBase[project] = base
	}
	// 185: بصمة الملفات اللي البرنامج نفسه كتبها بتتاخد من الديسك في بداية كل نقطة.
	// قبل كده كانت تفضل بصمة قديمة من النقطة اللي كتبتها (وgofmt كان بيغيّر الملف
	// بعد ما البصمة اتاخدت)، فالنقطة الجديدة كانت تقرا كتابة البرنامج كأنها من بره.
	e.ownMu.Lock()
	for rel := range e.ownWrites[project] {
		if full, err := safeJoin(dir, rel); err == nil {
			if fp := fileFingerprint(full); fp != "" {
				base[rel] = fp
			} else {
				delete(base, rel)
			}
		}
	}
	e.ownMu.Unlock()
	e.baseMu.Unlock()
	// 212: نقطة التأسيس بتتكتب من قالب جاهز من غير ما الموديل يتسأل. لو القالب
	// مش كفاية الفحوصات بترفضه والشغل العادي تحت هو اللي يكمّل.
	if e.scaffoldItem(project, dir, it) {
		return true
	}
	// The company ladder decides who works on each attempt: the rung is picked by
	// what went wrong last time (a build error stays with the builder, a repeated
	// failure climbs one rung), not by the attempt number alone.
	ladder := defaultLadder()
	level := lvlBuilder
	// A step interrupted mid-way leaves a draft checkpoint: the model continues from it
	// instead of starting over, so a crash does not waste the work or the tokens.
	resumeHint := ""
	if cp, err := e.g.Mem.LatestCheckpoint(project); err == nil && cp != nil && cp.Item == it.Num && cp.State == "draft" {
		resumeHint = "\n\nفي شغل محفوظ للنقطة دي من محاولة سابقة (" + cp.TS + "). راجع الملفات اللي موجودة وكمّلها بدل ما تبدأ من الصفر."
		e.emit(project, "info", "النظام", "", it.Num, "في مسودة محفوظة للنقطة دي، هنكملها بدل ما نبدأ من الأول")
	}
	// 174: نقطة واحدة بتاخد: نداء موديل + فحوصات (بناء/اختبار) + مراجعة. على ويندوز أول
	// نقطة بموديل حقيقي وأداة باردة بتعدي دقايق، والحالة كانت تفضل «شغالة» من غير أي
	// سطر جديد، فبتبان كأنها معلّقة. النبضة دي بتكتب كل دقيقة إن الشغل لسه ماشي وبياخد قد إيه.
	stopBeat := make(chan struct{})
	var beatWG sync.WaitGroup
	beatWG.Add(1)
	go func() { defer beatWG.Done(); e.itemHeartbeat(project, it.Num, stopBeat) }()
	defer func() { close(stopBeat); beatWG.Wait() }()
	formatTries := 0  // 191: تصحيح الصيغة لكل محاولة (بسقف)، مش مرة واحدة في النقطة
	emptyReviews := 0 // 204: مرات رفض المراجع من غير سبب
	lastReason := ""
	lastFilesHash := ""            // 191: بصمة ملفات آخر محاولة، لمنع إعادة نفس الحل
	lastFailFromGates := false     // 191: إعادة نفس المحتوى ممنوعة بس لما الفحص هو اللي رفض
	var lastFailGates []GateResult // 191: فحوصات آخر محاولة فاشلة، عشان السبب الحقيقي يتقرا
	var rollback []writtenFile
	// 183: محاولة فاشلة مابتسيبش ملفاتها البايظة تكسر النقط اللي بعدها: بترجع
	// الملفات اللي عدّلتها من النسخة المحفوظة، وبتشيل اللي أنشأتها.
	undo := func() {
		for _, w := range rollback {
			if w.Existed {
				if err := e.g.Mem.RestoreBackup(project, dir, w.Path, w.Stamp); err == nil {
					// 189: الرجوع نفسه تغيير من البرنامج، فالبصمة بتتحدث بعده فورًا.
					e.refreshFingerprint(project, dir, w.Path)
					continue
				}
			}
			if full, err := safeJoin(dir, w.Path); err == nil {
				_ = os.Remove(full)
				e.refreshFingerprint(project, dir, w.Path)
			}
		}
		rollback = nil
	}
	for attempt := 1; attempt <= e.MaxTry; attempt++ {
		undo()
		r.set(func(s *RunState) { s.Attempt = attempt })
		role, hint := e.ladderStep(level)
		if attempt > 1 {
			kind := ladderKindOf(strings.Split(feedback, "\n"), same)
			next := ladderNextLevel(level, kind, false)
			if next != level {
				e.emit(project, "info", "الشركة", "", it.Num, "تصعيد من "+ladder.ladderRoleAt(level).Arabic+" إلى "+ladder.ladderRoleAt(next).Arabic+" ("+string(kind)+")")
				// 208: لو الصعود بيوصل لنفس الموديل (مفيش موديل أقوى متاح) لازم يتقال صريح،
				// بدل ما يبان كأن السلم صعّد لموديل أقوى وهو بيكرر نفسه.
				if e.g.ladderSameModel(hint, e.ladderHintAt(next)) {
					e.emit(project, "info", "الشركة", "", it.Num, noStrongerModelText+" الدور الجديد: «"+ladder.ladderRoleAt(next).Arabic+"».")
				}
			}
			level = next
			role, hint = e.ladderStep(level)
		}
		// The first attempt plans before it builds, and that plan is the architect's
		// job. After that the ladder decides who works, not the architect split.
		if attempt == 1 {
			if arch, edit, _ := e.g.archPick(); arch != nil && edit != nil && arch.Model != edit.Model {
				role, hint = "المعماري", "auto-strong"
			}
		}
		prompt := e.stepPrompt(project, spec, dir, it, resumeHint)
		if feedback != "" {
			lastReason = feedback
			// 191: السبب الحقيقي من آخر تشغيل بيتحط في أول البرومبت، مش يتعاد زي ما هو.
			if d := gateFailureDigest(lastFailGates); d != "" {
				feedback = "السبب الحقيقي من آخر تشغيل:\n" + d + "\n\n" + feedback
			}
			sig := trunc(feedback, 80)
			if sig == lastSig {
				same++
			} else {
				same, lastSig = 0, sig
			}
			// 181: الرفض بسبب الصيغة مش زي رفض فحص: التصعيد لدور تاني هو اللي بيحلها،
			// فمابيوقفش بدري. الوقف عنده بس عند سقف المحاولات.
			isFormatReject := strings.HasPrefix(feedback, "ردك مفيهوش")
			// 204: رفض من غير سبب مش سبب لوقف النقطة
			isNoReason := feedback == reviewerNoReasonText
			if same >= 1 && !isFormatReject && !isNoReason {
				// 177: نفس الرفض مرتين ورا بعض معناه إن المحاولات العمياء مش هتضيف حاجة.
				// بنوقف النقطة بسبب مكتوب بدل ما نكمل لحد ٥ محاولات بنفس النتيجة.
				e.emit(project, "error", "الفحوصات", "", it.Num,
					fmt.Sprintf("النقطة %d اتوقفت: نفس سبب الرفض اتكرر مرتين (%s). مش هعيد نفس المحاولة تاني؛ النقطة محتاجة تعديل في الخطة أو قرار منك.",
						it.Num, firstLine(strings.TrimSpace(sig))))
				e.g.fireCheckFail(project, it.Num, feedback)
				return false
			}
			hist = append(hist, stuckStep{Action: "attempt", Target: it.Text, Error: sig})
			// 180: الرفض اللي بيتغير كل مرة مش حلقة: النقطة بتكمل لحد سقف المحاولات
			// وبعدها تتوقف بسبب مكتوب. اللي بيوقف بدري هو تكرار نفس الخطأ بالظبط.
			if v := detectStuck(hist); !isFormatReject && v.Verdict == "stuck" && v.Kind == "error" && attempt >= 3 {
				e.emit(project, "error", "الشركة", "", it.Num, "حلقة متكررة: "+v.Reason+" ("+v.Suggestion+")")
				e.g.fireCheckFail(project, it.Num, v.Reason)
				return false
			}
			prompt += "\n\nمحاولتك السابقة اترفضت للأسباب دي، صلّحها كلها:\n" + feedback
			if attempt > 3 {
				prompt += "\n(إنت المشرف دلوقتي: الفريق فشل ٣ مرات. صلّح بنفسك.)"
			}
		}
		// a checkpoint inside the step, not only at acceptance: if the process dies here,
		// the next start knows the item and the attempt it was on
		e.g.Mem.SaveCheckpoint(project, it.Num, fmt.Sprintf("بدأنا المحاولة %d (%s)", attempt, role), "started")
		out, err := e.call(ctx, r, project, role, hint, it.Num, []Msg{{"system", builderSystem}, {"user", prompt}})
		if err != nil {
			if ctx.Err() == nil {
				e.emit(project, "error", role, "", it.Num, "فشل استدعاء الموديل: "+err.Error())
			}
			return false
		}
		if e.g.getSettings().DebateMode && attempt == 1 { // writer vs attacker: one critique round before gates
			e.emit(project, "info", "الناقد", "", it.Num, "الناقد بيراجع الشغل قبل التطبيق")
			crit, cerr := e.call(ctx, r, project, "الناقد", "auto-strong", it.Num, []Msg{
				{"system", "إنت ناقد صارم. راجع الشغل التالي واشرح أهم غلطة أو نقص فيه بإيجاز، ولو سليم قول: سليم."},
				{"user", prompt + "\n\nالشغل المقترح:\n" + trunc(out, 40000)},
			})
			if cerr == nil && !strings.Contains(crit, "سليم") {
				out2, rerr := e.call(ctx, r, project, role, hint, it.Num, []Msg{
					{"system", builderSystem},
					{"user", prompt + "\n\nملاحظات الناقد، صلّحها:\n" + trunc(crit, 8000)},
				})
				if rerr == nil && strings.TrimSpace(out2) != "" {
					out = out2
				}
			}
		}
		if _, reqs := parseToolRequests(out); len(reqs) > 0 { // the model asked for outside info first
			if len(reqs) > mcpMaxCallsPerRound {
				reqs = reqs[:mcpMaxCallsPerRound]
			}
			var results strings.Builder
			for _, q := range reqs {
				ref, okRef := e.g.findTool(q.Server, q.Tool)
				if !okRef {
					results.WriteString("=== TOOL RESULT: " + q.Server + "/" + q.Tool + " ===\nخطأ: أداة غير متاحة\n=== END ===\n")
					e.emit(project, "tool", role, "", it.Num, "طلب أداة غير متاحة: "+q.Server+"/"+q.Tool)
					continue
				}
				e.emit(project, "tool", role, "", it.Num, "بيستخدم الأداة "+ref.Server+"/"+ref.Tool)
				res, callErr := e.g.mcpCallTool(ctx, ref, q.Args)
				if callErr != nil {
					results.WriteString("=== TOOL RESULT: " + ref.Server + "/" + ref.Tool + " ===\nخطأ: " + callErr.Error() + "\n=== END ===\n")
					e.emit(project, "tool", role, "", it.Num, "الأداة "+ref.Server+"/"+ref.Tool+" فشلت: "+callErr.Error())
					continue
				}
				small, before, after := e.g.compressAndLog("tool:"+ref.Server+"/"+ref.Tool, res, toolResultMaxChars)
				results.WriteString("=== TOOL RESULT: " + ref.Server + "/" + ref.Tool + " ===\n" + small + "\n=== END ===\n")
				if after < before {
					e.emit(project, "tool", role, "", it.Num, "الأداة "+ref.Server+"/"+ref.Tool+" ردت ("+fmt.Sprint(before)+" حرف، اتضغطت لـ "+fmt.Sprint(after)+")")
				} else {
					e.emit(project, "tool", role, "", it.Num, "الأداة "+ref.Server+"/"+ref.Tool+" ردت ("+fmt.Sprint(len(res))+" حرف)")
				}
			}
			out, err = e.call(ctx, r, project, role, hint, it.Num, []Msg{{"system", builderSystem}, {"user", prompt + "\n\nطلبت أدوات معلومات ودي نتايجها:\n" + results.String() + "\nدلوقتي كمّل ورد بالملفات النهائية كاملة بالشكل المطلوب."}})
			if err != nil {
				if ctx.Err() == nil {
					e.emit(project, "error", role, "", it.Num, "فشل استدعاء الموديل: "+err.Error())
				}
				return false
			}
		}
		if why := badOutput(out); why != "" {
			feedback = why
			e.emit(project, "error", role, e.State(project).Model, it.Num, "رد مرفوض: "+why)
			continue
		}
		builderModel := e.State(project).Model
		files := parseFiles(out)
		filesSource := "صيغة الملفات"
		if len(files) == 0 {
			filesSource = "بلوك كود"
			// 182: الرد ممكن يكون نص عادي فيه بلوك كود مسوّر: بنستخرجه كملف بدل ما نرفض.
			if got := parseFencedFiles(out, targetPathFromItem(it.Text)); len(got) > 0 {
				for _, f := range got {
					files = append(files, fileOut{Path: f.Path, Content: f.Content})
					e.emit(project, "info", role, "", it.Num,
						fmt.Sprintf("استخرجت ملف من بلوك كود: %s (سطر %d)", f.Path, f.Line))
				}
			}
		}
		if len(files) == 0 && formatTries < 3 {
			// 179: محاولة تصحيح واحدة صريحة قبل ما نرفض. قبل كده كان الطلب بيتكرر
			// بنفس الشكل وبيتوقف على «ردك مفيهوش ملفات» مرتين من غير فرصة تانية.
			formatTries++
			e.emit(project, "info", role, "", it.Num, "الرد مش بالصيغة: ببعت طلب تصحيح بالملف المطلوب وبمعيار القبول")
			want := targetPathFromItem(it.Text)
			if want == "" {
				want = "الملف اللي النقطة بتطلبه"
			}
			e.emit(project, "info", role, "", it.Num, "ببعت طلب تصحيح واحد: ابعت "+want+" بالصيغة")
			fix, ferr := e.call(ctx, r, project, role, hint, it.Num, []Msg{
				{"system", builderSystem},
				{"user", "ردك السابق مفيهوش ملفات بالصيغة المطلوبة. ابعت الملف " + want + " بالشكل ده بالظبط، من غير أي كلام قبلها أو بعدها:\n=== FILE: " + want + " ===\nالمحتوى الكامل\n=== END ===\n\nمعيار القبول من النقطة:\n" + it.Text + "\n\nالكود لازم يعمل اللي النقطة طلبته فعلًا، ومفيش اختبار متخطّى ولا كود هالو ورلد."},
			})
			if ferr == nil {
				if f2 := parseFiles(fix); len(f2) > 0 {
					out, files = fix, f2
				} else if got := parseFencedFiles(fix, targetPathFromItem(it.Text)); len(got) > 0 {
					filesSource = "بلوك كود"
					for _, f := range got {
						files = append(files, fileOut{Path: f.Path, Content: f.Content})
						e.emit(project, "info", role, "", it.Num,
							fmt.Sprintf("استخرجت ملف من بلوك كود: %s (سطر %d)", f.Path, f.Line))
					}
					out = fix
				}
			}
		}
		if len(files) == 0 {
			feedback = "ردك مفيهوش ولا ملف بالشكل المطلوب (=== FILE: path === ... === END ===)."
			e.emit(project, "error", role, e.State(project).Model, it.Num, "رد الموديل مش بالشكل المطلوب بعد محاولة تصحيح واحدة، وقفنا النقطة.")
			// 181: مفيش وقف فوري هنا. الرد المش بالصيغة بيرجع للمحاولة الجاية، والتصعيد
			// لدور تاني بيحصل زي الأول، والوقف بس عند سقف المحاولات بسبب مكتوب.
			continue
		}
		// 183: الملفات بتتحل بالنسبة لمجلد البناء (المجلد اللي فيه go.mod)، مش جذر
		// المشروع. قبل كده main.go كان بيتكتب في الجذر والبناء بيدور جوه healthservice.
		bdir := buildRoot(dir)
		// 191: نطاق النقطة أولًا: مفيش سيرفر ولا منفذ ولا ملف برّا اللي النقطة طلبته.
		if why := itemScopeViolation(it.Text, files); why != "" {
			feedback = why
			e.emit(project, "error", role, "", it.Num, why)
			e.g.fireCheckFail(project, it.Num, why)
			continue
		}
		// 199: شكل تستات الحالة السلبية بيتفحص قبل الكتابة، مش بعد ما go test تفشل.
		if why := negativeCaseStyleProblem(files); why != "" {
			feedback = why
			e.emit(project, "error", role, "", it.Num, why)
			e.g.fireCheckFail(project, it.Num, why)
			continue
		}
		if why := handlerCopyProblem(files); why != "" {
			feedback = why
			e.emit(project, "error", role, "", it.Num, why)
			e.g.fireCheckFail(project, it.Num, why)
			continue
		}
		if why := helloWorldViolation(it.Text, files); why != "" {
			feedback = why
			e.emit(project, "error", role, "", it.Num, why)
			e.g.fireCheckFail(project, it.Num, why)
			continue
		}
		// 191: نفس محتوى المحاولة اللي فشلت بالحرف مش هيغيّر النتيجة.
		h := filesHash(files)
		if h == lastFilesHash && lastFailFromGates {
			why := "نفس الملفات بالحرف زي المحاولة اللي فشلت — غيّر الحل نفسه مش الشكل"
			feedback = why
			e.emit(project, "error", role, "", it.Num, why)
			continue
		}
		lastFilesHash = h
		lastFailFromGates = false
		var wrote []string
		var attemptFiles []writtenFile
		bad := ""
		for _, f := range files {
			// 184: المسار بيتحل مرة واحدة بس: لو فيه اسم مجلد البناء أصلًا مايتضمّش تاني.
			full, relProj, relBuild, err := writeTarget(dir, bdir, f.Path)
			if err != nil || strings.HasPrefix(relProj, ".git/") || relProj == "SPEC.md" {
				bad += "مسار مرفوض: " + f.Path + "\n"
				continue
			}
			f.Path = relProj
			if ok, why := e.g.writeGate(role, f.Path, len(files)); !ok {
				bad += "مرفوض (" + f.Path + "): " + why + "\n"
				e.emit(project, "info", role, "", it.Num, "الكتابة اتوقفت: "+why)
				continue
			}
			if why := e.g.designCopyRefusal(f.Path, f.Content); why != "" { // A37: a design reference is learned from, never copied
				bad += "مرفوض (" + f.Path + "): " + why + "\n"
				e.emit(project, "info", role, "", it.Num, why)
				continue
			}
			// 184: الحارس بيتقارن بنفس مفاتيح اللقطة (نسبة لجذر المشروع)، والبصمة بتتحدث
			// بعد كل كتابة من البرنامج نفسه، فتغييرنا إحنا مش «تغيير من بره».
			if changed, why := conflictCheck(base, dir, relProj); changed {
				bad += "مرفوض (" + f.Path + "): " + why + "\n"
				e.emit(project, "info", role, "", it.Num, why)
				continue
			}
			// 180: تنظيف الحروف غير القياسية قبل الكتابة، مش بعد ما الفحص يرفض الملف
			if fixed, notes := asciiFix(f.Path, f.Content); fixed != f.Content {
				f.Content = fixed
				for _, n := range notes {
					e.emit(project, "info", role, "", it.Num, "تنظيف قبل الكتابة — "+n)
				}
			}
			stamp, _ := e.g.Mem.BackupBeforeWrite(project, dir, relProj)
			os.MkdirAll(filepath.Dir(full), 0o755)
			if err := os.WriteFile(full, []byte(f.Content), 0o644); err != nil {
				bad += "كتابة فشلت: " + relProj + "\n"
				continue
			}
			e.refreshFingerprint(project, dir, relProj) // our own write is the new baseline
			wrote = append(wrote, relBuild)
			attemptFiles = append(attemptFiles, writtenFile{Path: relProj, Stamp: stamp, Existed: stamp != ""})
		}
		// 183: قايمة اللي اتكتب في المحاولة دي، عشان تترجع لو المحاولة فشلت
		rollback = attemptFiles
		shown := make([]string, 0, len(attemptFiles))
		for _, w := range attemptFiles {
			shown = append(shown, w.Path)
		}
		// 183: مصدر الملفات بيتقال في كل مرة، عشان يبان إذا كانت جت من صيغة أو بلوك كود.
		if len(shown) == 0 {
			// 185: سطر فاضي مابيقولش حاجة. لو كل الملفات اترفضت، السبب بيتكتب.
			why := strings.TrimSpace(bad)
			if why == "" {
				why = "مفيش ملفات مقبولة"
			}
			e.emit(project, "write", role, e.State(project).Model, it.Num,
				"كتب: (مفيش — الملفات اترفضت: "+firstLine(why)+")")
		} else {
			e.emit(project, "write", role, e.State(project).Model, it.Num,
				"كتب: "+strings.Join(shown, ", ")+" (المصدر: "+filesSource+")")
		}
		if bad != "" {
			feedback = bad
			continue
		}
		// 181: الملفات اللي البرنامج بيكتبها بتتنسق قبل الفحص (gofmt -w). ده تصليح آلي
		// لحاجة معروفة، مش تسامح: الفحص بيفشل بس لو gofmt نفسه رجع خطأ.
		formatWrittenGo(bdir, wrote, func(msg string) {
			e.emit(project, "info", "الفحوصات", "", it.Num, msg)
		})
		// 185/189: gofmt بيغيّر الملف بعد الكتابة، فالبصمة بتتحدث بعده من نفس المكان.
		for _, w := range attemptFiles {
			e.refreshFingerprint(project, dir, w.Path)
		}
		if br := buildRoot(dir); br != dir {
			if rel, rerr := filepath.Rel(dir, br); rerr == nil && rel != "." {
				e.emit(project, "info", "الفحوصات", "", it.Num, "المشروع في "+filepath.ToSlash(rel)+"، والفحوصات بتشتغل جواه")
			}
		}
		// z237: خطوة صغيرة أول، وفحص رخيص قبل أي أداة. خطأ نحوي واحد كان بياخد
		// تركيب الأدوات + الفحوصات الكاملة (بناء وتستات) عشان يرجع بنفس الرسالة.
		if why := quickSyntaxProblem(dir, attemptFiles); why != "" {
			feedback = why
			e.emit(project, "error", "الفحوصات", "", it.Num, why)
			e.g.fireCheckFail(project, it.Num, why)
			continue
		}
		e.ensureTools(project, dir, it.Num) // Go and friends: install what is missing first
		rs, err := e.Gates(dir)
		if err != nil {
			e.emit(project, "error", "الفحوصات", "", it.Num, err.Error())
			return false
		}
		// 178: الفحوصات اللي بتفترض وجود تستات (تشغيل الاختبارات، النسخة النظيفة، التكامل)
		// مش شغل النقطة، شغلها الفحص النهائي. قبل كده كانت بتفشّل النقطة اللي لسه
		// هتكتب التستات، وده اللي خلى نقطة main.go تفشل.
		lastFailGates = rs
		failed, ftxt := itemFailedGates(rs)
		passed := PassedIDs(rs)
		e.emit(project, "gate", "الفحوصات", "", it.Num, fmt.Sprintf("عدّى %d فحص، فشل %d", len(passed), len(failed)))
		// 177: سطر لكل فحص: اسمه وحكمه، ولو فشل الأمر وكود الخروج وأول ١٠ أسطر من المخرج.
		for _, r := range rs {
			if !r.Applicable {
				continue
			}
			line := "فحص " + r.Name + ": "
			if r.Passed {
				line += "عدّى"
				if r.Note != "" {
					line += " (" + firstLine(r.Note) + ")"
				}
				e.emit(project, "info", "الفحوصات", "", it.Num, line)
				continue
			}
			why := ""
			if len(r.Findings) > 0 {
				why = fmt.Sprint(r.Findings[0].Msg)
			}
			e.emit(project, "error", "الفحوصات", "", it.Num, line+"فشل — "+firstLines(why, 10))
		}
		// 177: القاعدة على مستوى النقطة بقت مطابقة لهدفها: أي فحص اتطبّق وفشل بيرفض،
		// والبناء مطلوب لو النقطة كتبت كود. الاختبارات بتتطبق على المشروع في آخر التشغيل،
		// مش على النقطة اللي لسه هتكتبها. قبل كده كانت نقطة هدفها go.mod مستحيلة.
		if verr := VerifyItemGates(dir, rs, files, it.Text); verr != nil {
			if firstFail == nil {
				firstFail = rs
			}
			feedback = verr.Error()
			lastFailFromGates = true
			e.emit(project, "error", "الفحوصات", "", it.Num, feedback)
			e.g.fireCheckFail(project, it.Num, feedback)
			continue
		}
		if len(failed) > 0 {
			if firstFail == nil {
				firstFail = rs
			}
			feedback = ftxt
			lastFailFromGates = true
			e.emit(project, "error", "الفحوصات", "", it.Num, strings.TrimSpace(feedback))
			e.g.fireCheckFail(project, it.Num, feedback)
			continue
		}
		// the code is written and the checks pass: save the step now, so a crash before
		// the review or the acceptance cannot lose it. The draft commit is the restore point.
		e.g.Mem.SaveCheckpoint(project, it.Num, fmt.Sprintf("الكود اتكتب والفحوصات عدّت (محاولة %d)", attempt), "draft")
		if h, err := GitCommit(dir, fmt.Sprintf("مسودة النقطة %d (محاولة %d)", it.Num, attempt)); err == nil && h != "" {
			e.emit(project, "info", "النظام", "", it.Num, "حفظنا مسودة النقطة (git "+h+")")
		}
		// independent review by a separate call. It gets the project as it is on disk (every
		// file name, then contents up to the budget), not only the files this reply touched:
		// a reviewer that cannot see src/add.js says "the file is missing" about a file that exists.
		var changed []string
		for _, f := range files {
			changed = append(changed, filepath.ToSlash(f.Path))
		}
		reviewCtx := "المواصفات:\n" + trunc(spec, 2000) + "\n\nالنقطة " + fmt.Sprint(it.Num) + ":\n" + it.Text +
			"\n\nالملفات اللي اتكتبت في المحاولة دي: " + strings.Join(changed, ", ") +
			"\n\n" + e.readProjectContext(dir, e.contextBudget()) +
			"\n\n" + reviewerFilesBlock(files, 12000) +
			"\nالفحوصات اللي البرنامج نفسه شغّلها على الشغل ده وعدّت: " + strings.Join(passed, ", ") +
			"\nالبرنامج هو اللي بيشغّل البناء والاختبارات بنفسه، مش إنت. الملفات اللي فوق هي المشروع كله دلوقتي: ملف مش في القايمة يبقى مش موجود فعلًا، وملف في القايمة يبقى موجود ولو مكنتش شوفت محتواه كامل."
		rv, err := e.call(ctx, r, project, "المراجع", "auto-strong!avoid="+builderModel, it.Num, []Msg{{"system", reviewerSystem}, {"user", reviewCtx}})
		if err != nil {
			if ctx.Err() == nil {
				e.emit(project, "error", "المراجع", "", it.Num, err.Error())
			}
			return false
		}
		first := strings.TrimSpace(strings.SplitN(strings.TrimSpace(rv), "\n", 2)[0])
		// 204: رفض من غير سبب مش رفض. بيتعاد النداء مرة، ولو رجع فاضي تاني بيتسجل
		// بسبب واضح والنقطة بتكمل — ممنوع توقف نهائي على نص فاضي.
		if !strings.HasPrefix(strings.ToUpper(first), "VERDICT: PASS") && reviewerSaysNothing(rv) {
			e.emit(project, "info", "المراجع", "", it.Num, "المراجع رجّع رفض من غير سبب — بنعيد النداء")
			rv2, err2 := e.call(ctx, r, project, "المراجع", "auto-strong!avoid="+builderModel, it.Num,
				[]Msg{{"system", reviewerSystem}, {"user", reviewCtx + "\n\n(الرد لازم يبدأ بـVERDICT: PASS أو VERDICT: FAIL، ولو FAIL لازم سبب مكتوب.)"}})
			if err2 == nil && !reviewerSaysNothing(rv2) {
				rv = rv2
				first = strings.TrimSpace(strings.SplitN(strings.TrimSpace(rv), "\n", 2)[0])
			}
			if reviewerSaysNothing(rv) {
				emptyReviews++
				feedback = reviewerNoReasonText
				e.emit(project, "error", "المراجع", "", it.Num, reviewerNoReasonText)
				if emptyReviews >= 3 {
					e.emit(project, "info", "المراجع", "", it.Num, "المراجع مارجّعش سبب ٣ مرات — بنكمّل النقطة بمراجعة البرنامج نفسه")
				}
				continue
			}
		}
		if !strings.HasPrefix(strings.ToUpper(first), "VERDICT: PASS") {
			feedback = reviewerRejectFeedback(rv)
			e.emit(project, "review", "المراجع", e.State(project).Model, it.Num, "رفض: "+strings.TrimSpace(rv))
			continue
		}
		e.emit(project, "review", "المراجع", e.State(project).Model, it.Num, "وافق")
		if dn := defaultsNote(rv); dn != "" { // 178: القرار المفتوح بيتكتب افتراضي، مش يختفي
			e.emit(project, "info", "المراجع", "", it.Num, "افتراضي مقبول: "+dn)
		}
		// 178: نفس مطابقة النقطة بتتطبق هنا كمان. نقطة هدفها ملف إعداد واحد مش
		// معقول نطلب منها ٣ فحوصات، والقاعدة القديمة كانت بترفضها بعد ما كل حاجة عدت.
		needPass := e.MinPass
		if !anyCodeFile(files) {
			// 179: نقطة هدفها ملف إعدادات بطبيعتها مالهاش فحص. تتقبل لما كل اللي
			// اتطبّق عدّى (صفر فشل)، مش تتطلب فحص ناجح واحد.
			needPass = 0
		}
		if err := e.g.Mem.Accept(project, it.Num, passed, needPass); err != nil {
			e.emit(project, "error", "النظام", "", it.Num, err.Error())
			return false
		}
		e.g.Mem.SaveCheckpoint(project, it.Num, "اتقبلت النقطة", "")
		if h, err := GitCommit(dir, fmt.Sprintf("النقطة %d: %s", it.Num, trunc(it.Text, 60))); err == nil && h != "" {
			e.emit(project, "info", "النظام", "", it.Num, "حفظنا نسخة (git "+h+")")
		}
		// self-review runs inside the run itself, right after the item is accepted:
		// the program reads what just landed and lists what is still weak. Local
		// analysis only, no model call, so a run never waits on it.
		sr := e.SelfReview
		if sr == nil {
			sr = e.g.selfReviewRun
		}
		if props, files, err := sr(project, dir); err == nil && len(props) > 0 {
			names := ""
			for i, p := range props {
				if i == 3 {
					break
				}
				if names != "" {
					names += "، "
				}
				names += p.Title
			}
			e.emit(project, "review", "المراجعة الذاتية", "", it.Num, "بعد القبول: "+fmt.Sprint(len(props))+" اقتراح في "+fmt.Sprint(files)+" ملف — "+names)
		}
		if attempt > 1 && firstFail != nil { // a fixed mistake becomes a general lesson
			_, ftxt := summarize(firstFail)
			sig := "gate"
			for _, g := range firstFail {
				if g.Applicable && !g.Passed {
					sig = g.ID
					break
				}
			}
			e.g.Mem.AddLesson(Lesson{Category: "gate", Cause: trunc(strings.ReplaceAll(ftxt, "\n", " "), 220), Signature: sig, Rule: "اتأكد إن الفحص ده يعدّي قبل ما تسلّم"})
		}
		// z239: القرار بيرجع للمشروع نفسه، مش للمستخدم بس. الخطوة الجاية بتشوفه.
		e.g.logDecisionFor(project, "run",
			"النقطة "+fmt.Sprint(it.Num)+" اتقبلت: "+trunc(strings.ReplaceAll(it.Text, "\n", " "), 120),
			"الفحوصات عدّت والمراجع وافق")
		e.emit(project, "done", "المدير", "", it.Num, "النقطة "+fmt.Sprint(it.Num)+" اتقبلت ✓")
		return true
	}
	undo() // 183: مفيش ملفات بايظة تفضل في المشروع بعد ما النقطة تتوقف
	// 180: سقف المحاولات الإجمالي بيتقال بسببه، مش بس «فشلت».
	if lastReason != "" {
		e.emit(project, "error", "الفحوصات", "", it.Num,
			fmt.Sprintf("النقطة %d اتوقفت بعد %d محاولات. آخر سبب رفض: %s", it.Num, e.MaxTry, firstLine(strings.TrimSpace(lastReason))))
	}
	return false
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "..."
	}
	return s
}

// ---------------------------------------------------------------- spec approval

func specHash(spec []byte) string { return sha(spec) }

func specApproved(dir string, spec []byte) bool {
	b, err := os.ReadFile(filepath.Join(dir, ".spec-approved"))
	return err == nil && strings.TrimSpace(string(b)) == specHash(spec)
}

var _ = http.StatusOK

var refusalRe = regexp.MustCompile(`(?i)^\s*(i apologize|i cannot|i can't|i'm sorry|sorry, but|as an ai)`)

// badOutput rejects empty or refusal replies and replies cut in the middle of a code block (idea from Sovereign).
func badOutput(s string) string {
	t := strings.TrimSpace(s)
	if t == "" {
		return "الرد فاضي."
	}
	if len(t) < 300 && refusalRe.MatchString(t) {
		return "الموديل رفض أو اعتذر بدل ما ينفذ. نفّذ المطلوب."
	}
	if strings.Count(t, "```")%2 == 1 {
		return "الرد اتقطع في نص كتلة كود. ابعت الملفات كاملة."
	}
	return ""
}

// toolsLine tells the builder what is really installed, so it picks a stack whose tests can run on this PC.
func toolsLine() string {
	var have []string
	for _, t := range []string{"node", "npm", "go", "python3", "python", "git", "docker"} {
		if _, err := exec.LookPath(t); err == nil {
			have = append(have, t)
		}
	}
	s := "الأدوات المنصبة على الجهاز: " + strings.Join(have, ", ") + ". استخدم تقنية اختباراتها تشتغل بالأدوات دي بس."
	hasNode := false
	for _, t := range have {
		if t == "node" {
			hasNode = true
		}
	}
	if hasNode {
		s += " لو المواصفات ما حددتش تقنية: استخدم JavaScript على Node.js بدون مكتبات خارجية، وملف package.json فيه \"scripts\": {\"test\": \"node --test\"}، والاختبارات بـ node:test و node:assert في ملفات *.test.js."
	}
	return s
}
