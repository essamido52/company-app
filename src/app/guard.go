package app

// z261: «حارس» — خدمة محلية بتراقب مشاريع، ولو فحص حقيقي بقى أحمر بتشغّل نفس حلقة
// الإصلاح الموجودة، وبعدها بتكتب تقرير على القرص.
//
// نفس الكود ده هو اللي هيشتغل على سيرفر بعدين: البرنامج بيندا بـ`-guard` من غير
// واجهة، فالسيرفر = مكان تاني بيشغّل نفس الملف. مفيش أي مسار خاص بالسيرفر هنا.
//
// المبادئ:
//   - الكشف مابيحتاجش مفتاح ولا موديل: RunGates الحقيقية على القرص.
//   - الإصلاح بيستخدم حلقة الإصلاح نفسها (سقف ٦ محاولات، نفس الرسائل).
//   - لو مفيش موديل متاح، بيتسجل إنه محتاج موديل، ومابيدّعيش إنه صلّح.
//   - مشروع سليم: صفر نداءات وصفر كتابة في المشروع.
//   - التقرير ملفات (JSONL + ماركداون) مش قاعدة بيانات.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// GuardEvery: الفاصل الافتراضي بين دورات الفحص.
const GuardEvery = 5 * time.Minute

// GuardEntry: حدث واحد في تقرير الحارس.
type GuardEntry struct {
	At       string        `json:"at"`
	Project  string        `json:"project"`
	Before   string        `json:"before"` // healthy | red | unknown
	After    string        `json:"after"`
	Repaired bool          `json:"repaired"`
	Attempts int           `json:"attempts"`
	Red      []RepairCheck `json:"red,omitempty"`
	Changed  []string      `json:"changed,omitempty"`
	Note     string        `json:"note,omitempty"`
	Error    string        `json:"error,omitempty"`
}

// GuardProject: آخر حالة معروفة لمشروع.
type GuardProject struct {
	At       string `json:"at"`
	Status   string `json:"status"`
	Message  string `json:"message"`
	Repaired bool   `json:"repaired"`
	Attempts int    `json:"attempts"`
}

// GuardStatus: حالة الحارس للشاشة.
type GuardStatus struct {
	Running  bool                    `json:"running"`
	Every    string                  `json:"every"`
	Projects []string                `json:"projects"`
	Last     map[string]GuardProject `json:"last"`
	ReportAt string                  `json:"report_at"`
	Report   []string                `json:"report"` // آخر ٥ سطور من الملخص، للشاشة
	Ticks    int                     `json:"ticks"`
}

// Guard: المراقب نفسه.
type Guard struct {
	g     *Gateway
	mu    sync.Mutex
	on    bool
	every time.Duration
	projs []string
	last  map[string]GuardProject
	ticks int
	stop  chan struct{}
	wg    sync.WaitGroup
}

func newGuard(g *Gateway) *Guard {
	return &Guard{g: g, every: GuardEvery, last: map[string]GuardProject{}}
}

// guardDir: مكان التقرير.
func (g *Gateway) guardDir() string { return filepath.Join(g.P.Data(), "guard") }

func (gu *Guard) reportPath(day string) string {
	return filepath.Join(gu.g.guardDir(), "report-"+day+".jsonl")
}

func (gu *Guard) latestPath() string { return filepath.Join(gu.g.guardDir(), "latest.md") }

// writeEntry: سطر في الـJSONL + إعادة كتابة الملخص بالعربي.
func (gu *Guard) writeEntry(e GuardEntry) error {
	if err := os.MkdirAll(gu.g.guardDir(), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(gu.reportPath(time.Now().Format("2006-01-02")), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return gu.writeSummary()
}

// writeSummary: latest.md — الحكاية بالعربي للي بيقرا بالعين.
func (gu *Guard) writeSummary() error {
	gu.mu.Lock()
	names := append([]string(nil), gu.projs...)
	last := make(map[string]GuardProject, len(gu.last))
	for k, v := range gu.last {
		last[k] = v
	}
	ticks := gu.ticks
	on := gu.on
	gu.mu.Unlock()
	sort.Strings(names)
	var b strings.Builder
	b.WriteString("# تقرير الحارس\n\n")
	b.WriteString("آخر تحديث: " + time.Now().Format("2006-01-02 15:04:05") + "\n\n")
	b.WriteString("الحالة: " + map[bool]string{true: "شغال", false: "واقف"}[on] +
		"، عدد الدورات: " + itoa(ticks) + "\n\n")
	if len(names) == 0 {
		b.WriteString("مفيش مشاريع مراقبة لسه.\n")
	}
	for _, n := range names {
		st, ok := last[n]
		if !ok {
			b.WriteString("- " + n + ": لسه ماتفحصش\n")
			continue
		}
		verdict := map[string]string{"healthy": "سليم", "red": "أحمر", "unknown": "مش قادر أتأكد"}[st.Status]
		if verdict == "" {
			verdict = st.Status
		}
		line := "- " + n + ": " + verdict + " (آخر فحص " + st.At + ")"
		if st.Repaired {
			line += " — اتصلح في " + arabicDigits(st.Attempts) + " محاولة"
		}
		b.WriteString(line + "\n")
		if st.Message != "" {
			b.WriteString("  " + firstLine(st.Message) + "\n")
		}
	}
	return os.WriteFile(gu.latestPath(), []byte(b.String()), 0o644)
}

// Start: تشغيل المراقبة. بيبدأ فورًا بدورة، وبعدها كل every.
func (gu *Guard) Start(projects []string, every time.Duration) error {
	if every <= 0 {
		every = GuardEvery
	}
	var clean []string
	for _, p := range projects {
		if p = strings.TrimSpace(p); p != "" {
			clean = append(clean, p)
		}
	}
	if len(clean) == 0 {
		return errText("مفيش مشروع محدد للمراقبة")
	}
	gu.mu.Lock()
	if gu.on {
		gu.mu.Unlock()
		return errText("الحارس شغال بالفعل")
	}
	gu.on = true
	gu.every = every
	gu.projs = clean
	gu.ticks = 0
	gu.stop = make(chan struct{})
	stop := gu.stop
	gu.mu.Unlock()
	gu.wg.Add(1)
	go func() {
		defer gu.wg.Done()
		gu.tick()
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				gu.tick()
			}
		}
	}()
	return nil
}

// Stop: إيقاف المراقبة.
func (gu *Guard) Stop() {
	gu.mu.Lock()
	if !gu.on {
		gu.mu.Unlock()
		return
	}
	gu.on = false
	close(gu.stop)
	gu.mu.Unlock()
	gu.wg.Wait()
}

// Status: اللي الشاشة بتقراه.
func (gu *Guard) Status() GuardStatus {
	gu.mu.Lock()
	defer gu.mu.Unlock()
	st := GuardStatus{Running: gu.on, Every: gu.every.String(), Projects: append([]string(nil), gu.projs...),
		Last: map[string]GuardProject{}, Ticks: gu.ticks}
	for k, v := range gu.last {
		st.Last[k] = v
	}
	if b, err := os.Stat(gu.latestPath()); err == nil {
		st.ReportAt = b.ModTime().Format("2006-01-02 15:04:05")
	}
	st.Report = guardReportTail(gu.latestPath(), 5)
	return st
}

// tick: دورة واحدة على كل المشاريع. الكشف مابيحتاجش موديل، والإصلاح بيلزمه.
func (gu *Guard) tick() {
	gu.mu.Lock()
	projs := append([]string(nil), gu.projs...)
	gu.ticks++
	gu.mu.Unlock()
	ctx := context.Background()
	for _, p := range projs {
		e := gu.g.engine()
		before, derr := e.DiagnoseRepair(p)
		entry := GuardEntry{At: time.Now().Format("2006-01-02 15:04:05"), Project: p, Before: before.Status, After: before.Status}
		if derr != nil {
			entry.Error = derr.Error()
			entry.Before, entry.After = "unknown", "unknown"
		} else {
			entry.Red = before.Red
			if before.Status == "red" {
				after, attempts, changed, rerr := e.RepairProjectSync(ctx, p)
				entry.After = after.Status
				entry.Attempts = attempts
				entry.Repaired = after.Status == "healthy"
				entry.Changed = changed
				entry.Red = after.Red
				if rerr != nil {
					entry.Error = rerr.Error()
					entry.Note = "الإصلاح مابدأش: " + rerr.Error()
				}
			}
		}
		if entry.Note == "" {
			entry.Note = guardNote(entry)
		}
		gu.mu.Lock()
		gu.last[p] = GuardProject{At: entry.At, Status: entry.After, Message: entry.Note,
			Repaired: entry.Repaired, Attempts: entry.Attempts}
		gu.mu.Unlock()
		_ = gu.writeEntry(entry)
	}
}

// guardNote: سطر واحد يفهمه المستخدم عن نتيجة الدورة.
func guardNote(e GuardEntry) string {
	switch {
	case e.Before == "healthy":
		return "المشروع سليم — مفيش أي تعديل"
	case e.Before == "unknown":
		return "مش قادر أتأكد من المشروع (فحص ماشتغلش) — مالمستوش"
	case e.Repaired:
		return "كان أحمر واتصلح في " + arabicDigits(e.Attempts) + " محاولة"
	case e.Attempts > 0:
		return "كان أحمر وفضل أحمر بعد " + arabicDigits(e.Attempts) + " محاولة"
	default:
		return "كان أحمر وماحاولتش أصلحه"
	}
}

// errText: خطأ نصي بسيط من غير تبعيات.
type errText string

func (e errText) Error() string { return string(e) }

// registerGuard: بدء/إيقاف/حالة الحارس من الشاشة (ونفس المسارات تنفع للسيرفر).
func (g *Gateway) registerGuard(mux *http.ServeMux) {
	g.regAPI(mux, "/api/guard/status", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, g.guard().Status())
	})
	g.regAPI(mux, "/api/guard/start", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Projects []string `json:"projects"`
			Project  string   `json:"project"`
			Every    int      `json:"every_minutes"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		projects := in.Projects
		if len(projects) == 0 && strings.TrimSpace(in.Project) != "" {
			projects = []string{in.Project}
		}
		every := time.Duration(in.Every) * time.Minute
		if in.Every <= 0 {
			every = GuardEvery
		}
		if err := g.guard().Start(projects, every); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		jsonOut(w, map[string]any{"ok": true, "message": "الحارس بدأ يراقب " + itoa(len(projects)) + " مشروع", "status": g.guard().Status()})
	})
	g.regAPI(mux, "/api/guard/stop", func(w http.ResponseWriter, r *http.Request) {
		g.guard().Stop()
		jsonOut(w, map[string]any{"ok": true, "message": "الحارس وقف", "status": g.guard().Status()})
	})
}

// guard: الحارس الواحد بتاع الجيت واي (يتولد مرة واحدة).
func (g *Gateway) guard() *Guard {
	g.guardMu.Lock()
	defer g.guardMu.Unlock()
	if g.guardSvc == nil {
		g.guardSvc = newGuard(g)
	}
	return g.guardSvc
}

// guardReportTail: آخر n سطر من ملخص التقرير، عشان الشاشة تعرض الحكاية من غير ما
// تقرا الملف كله. سطور فاضية وعناوين ماركداون بتتشال.
func guardReportTail(path string, n int) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		out = append(out, l)
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}
