package app

// z249: وضع «إصلاح مشروع موجود» — القطعة الأولى: التشخيص.
//
// اللي مو طالبه: لو المشروع سليم، البرنامج يقول «المشروع سليم أصلًا» ويقف، **من غير
// أي نداء موديل**. التشخيص هنا هو نفس الفحوصات الحقيقية اللي بتشتغل في آخر أي رن:
// مابيكلمش موديل، ومابيعدّلش ولا بايت في المشروع.
//
// ولو الفحوصات ماشتغلتش (أداة مش منصبة أو نوع مشروع مش معروف) مابنقولش «سليم»:
// بنقول إننا مش قادرين نتأكد، وليه. «سليم» ادعاء، والادعاء محتاج فحص اشتغل.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// RepairMaxAttempts: سقف المحاولات في حلقة الإصلاح. الرقم بيتقال للمستخدم
// («محاولة ٢ من ٦») عشان يعرف هو فين، ومابيتغيرش في نص الحلقة.
const RepairMaxAttempts = 6

// RepairCheck: فحص واحد في التشخيص: هويته، اسمه اللي بيظهر للمستخدم، وسببه.
type RepairCheck struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Why  string `json:"why,omitempty"`
}

// RepairDiagnosis: نتيجة التشخيص كاملة. Status واحدة من تلاتة:
// healthy (مفيش حاجة تتصلح) / red (فيه فحص فاشل وسببه) / unknown (في فحص ماشتغلش).
type RepairDiagnosis struct {
	Project     string        `json:"project"`
	Status      string        `json:"status"`
	Message     string        `json:"message"`
	Ran         int           `json:"ran"`
	Red         []RepairCheck `json:"red,omitempty"`
	Unknown     []RepairCheck `json:"unknown,omitempty"`
	MaxAttempts int           `json:"max_attempts"`
	ModelCalls  int           `json:"model_calls"`
}

// repairNames: أسماء الفحوصات في سطر واحد للمستخدم.
func repairNames(cs []RepairCheck) string {
	names := make([]string, 0, len(cs))
	for _, c := range cs {
		names = append(names, c.Name)
	}
	return strings.Join(names, "، ")
}

// diagnoseGates turns a real gate run into the three honest states. It never guesses:
// a check that did not run is "unknown", never "healthy".
func diagnoseGates(project string, rs []GateResult) RepairDiagnosis {
	d := RepairDiagnosis{Project: project, MaxAttempts: RepairMaxAttempts}
	for _, r := range rs {
		if !r.Applicable {
			continue // فحص مش بينطبق على المشروع ده
		}
		d.Ran++
		switch {
		case r.Unverified:
			d.Unknown = append(d.Unknown, RepairCheck{r.ID, r.Name, r.Why})
		case r.Passed, noTestsOnly(r):
			// عدّى، أو مفيش تستات تتشغّل أصلًا: مش أحمر ومش محتاج إصلاح
		default:
			why := ""
			if len(r.Findings) > 0 {
				why = fmt.Sprint(r.Findings[0].Msg)
			}
			d.Red = append(d.Red, RepairCheck{r.ID, r.Name, why})
		}
	}
	switch {
	case d.Ran == 0:
		// مفيش فحص اتنفّذ على المشروع ده خالص: «سليم» هنا ادعاء من غير دليل.
		d.Status = "unknown"
		d.Message = "مفيش أي فحص اتنفّذ على المشروع ده، فمش هقول إنه سليم"
	case len(d.Red) > 0:
		d.Status = "red"
		d.Message = fmt.Sprintf("المشروع فيه %d فحص أحمر محتاج إصلاح: %s", len(d.Red), repairNames(d.Red))
	case len(d.Unknown) > 0:
		d.Status = "unknown"
		d.Message = "مش قادر أتأكد إن المشروع سليم: " + repairNames(d.Unknown) +
			" ماشتغلش، ومش هقول سليم من غير فحص اشتغل"
	default:
		d.Status = "healthy"
		d.Message = fmt.Sprintf("المشروع سليم أصلًا: %d فحص عدّى، ومفيش حاجة محتاجة إصلاح", d.Ran)
	}
	return d
}

// DiagnoseRepair runs the real gates on the project and reports the honest state.
// No model is called here, by construction: there is no model path in this function.
func (e *Engine) DiagnoseRepair(project string) (RepairDiagnosis, error) {
	dir := e.projDir(project)
	if !isDir(dir) {
		return RepairDiagnosis{}, errors.New("المشروع «" + project + "» مش موجود في مجلد المشاريع")
	}
	rs, err := e.Gates(dir)
	if err != nil {
		return RepairDiagnosis{}, fmt.Errorf("الفحوصات ماتشغلتش: %v", err)
	}
	return diagnoseGates(project, rs), nil
}

// registerRepair: تشخيص وضع الإصلاح. قراءة بس: مابيعدّلش المشروع ومابيكلمش موديل.
func (g *Gateway) registerRepair(mux *http.ServeMux) {
	g.regAPI(mux, "/api/repair/diagnose", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Project string `json:"project"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		project := strings.TrimSpace(in.Project)
		if project == "" {
			writeErr(w, 400, "مفيش مشروع محدد للتشخيص")
			return
		}
		d, err := g.engine().DiagnoseRepair(project)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		jsonOut(w, d)
	})
	// z251: بدء وضع الإصلاح. بيرجّع التشخيص فورًا، والحلقة بتكمّل في الخلفية وبتكتب
	// تقدّمها في سجل المشروع اللي الشاشة بتقراه (نفس مسار الرن العادي).
	g.regAPI(mux, "/api/repair/start", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Project string `json:"project"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		project := strings.TrimSpace(in.Project)
		if project == "" {
			writeErr(w, 400, "مفيش مشروع محدد للإصلاح")
			return
		}
		d, err := g.engine().StartRepair(project)
		if err != nil {
			if d.Status == "healthy" || d.Status == "unknown" {
				jsonOut(w, map[string]any{"diagnosis": d, "started": false, "message": err.Error()})
				return
			}
			writeErr(w, 400, err.Error())
			return
		}
		jsonOut(w, map[string]any{"diagnosis": d, "started": d.Status == "red"})
	})
}

// arabicDigits: الأرقام بالشكل اللي مو كتب بيه («محاولة ٢ من ٦»).
func arabicDigits(n int) string {
	s := fmt.Sprint(n)
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune('٠' + (r - '0'))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// repairAttemptLine: السطر اللي بيتعرض وهو شغال، عشان المستخدم يعرف هو فين.
func repairAttemptLine(attempt int) string {
	return "محاولة " + arabicDigits(attempt) + " من " + arabicDigits(RepairMaxAttempts)
}

// repairCapMessage: عند السقف، الرسالة بتقول أنهي فحص لسه أحمر وليه — مش «فشل» وبس.
func repairCapMessage(d RepairDiagnosis) string {
	if len(d.Red) > 0 {
		var b strings.Builder
		b.WriteString("وقفت عند " + arabicDigits(RepairMaxAttempts) + " محاولات والفحص لسه أحمر:\n")
		for _, c := range d.Red {
			b.WriteString("- " + c.Name)
			if why := firstLine(c.Why); why != "" {
				b.WriteString(": " + why)
			}
			b.WriteString("\n")
		}
		return strings.TrimRight(b.String(), "\n")
	}
	if len(d.Unknown) > 0 {
		return "وقفت عند " + arabicDigits(RepairMaxAttempts) + " محاولات، والفحص اللي لسه مش متحقق: " + repairNames(d.Unknown)
	}
	return "المشروع بقى سليم قبل ما نوصل للسقف"
}

// ---------------------------------------------------------------- حلقة الإصلاح

// repairPrompt: اللي بيتبعت للموديل في كل محاولة: الفحوصات الحمرا بسبابها، وملفات
// المشروع، واللي فشل في المحاولة اللي قبلها. الطلب صريح: ملفات كاملة.
func repairPrompt(d RepairDiagnosis, dir, feedback string) string {
	var b strings.Builder
	b.WriteString("المشروع موجود على القرص وفيه فحوصات فاشلة. صلّحه.\n")
	b.WriteString("الفحوصات الحمرا:\n")
	for _, c := range d.Red {
		b.WriteString("- " + c.Name)
		if why := firstLine(c.Why); why != "" {
			b.WriteString(": " + why)
		}
		b.WriteString("\n")
	}
	if feedback != "" {
		b.WriteString("\nنتيجة المحاولة اللي قبلها:\n" + firstLines(feedback, 20) + "\n")
	}
	if tree := projectFileList(dir, 40); tree != "" {
		b.WriteString("\nملفات المشروع:\n" + tree + "\n")
	}
	b.WriteString("\nابعت الملفات الكاملة اللي تصلّح بيها، بالشكل:\n=== FILE: مسار/الملف ===\nالمحتوى الكامل\n=== END ===\n" +
		"ماتكتبش كلام برا الملفات، وماتشيلش اختبارات موجودة، وماتغيّرش حاجة مش محتاجة تغيير.\n")
	return b.String()
}

// projectFileList: شجرة مختصرة للملفات، عشان الموديل يعرف يعدّل إيه من غير ما نرمي
// عليه المشروع كله.
func projectFileList(dir string, max int) string {
	var out []string
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d == nil {
			return nil
		}
		if d.IsDir() {
			if skipDirs[d.Name()] && p != dir {
				return filepath.SkipDir
			}
			return nil
		}
		if len(out) >= max {
			return filepath.SkipAll
		}
		if codeExt[strings.ToLower(filepath.Ext(p))] {
			if rel, e := filepath.Rel(dir, p); e == nil {
				out = append(out, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	sort.Strings(out)
	return strings.Join(out, "\n")
}

// writeRepairFiles: كتابة آمنة: المسار لازم يفضل جوه المشروع، والنسخة القديمة بتتحفظ
// قبل الكتابة، والبصمة بتتحدّث بعدها عشان حارس التعارض مايفتكرش إن حد من بره عدّل.
func (e *Engine) writeRepairFiles(project, dir string, files []fileOut) string {
	var bad []string
	for _, f := range files {
		full, err := safeJoin(dir, f.Path)
		if err != nil {
			bad = append(bad, f.Path+": مسار مرفوض")
			continue
		}
		rel, _ := filepath.Rel(dir, full)
		if _, err := e.g.Mem.BackupBeforeWrite(project, dir, rel); err != nil {
			bad = append(bad, f.Path+": النسخة الاحتياطية فشلت")
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			bad = append(bad, f.Path+": المجلد ماتعملش")
			continue
		}
		if err := os.WriteFile(full, []byte(f.Content), 0o644); err != nil {
			bad = append(bad, f.Path+": الكتابة فشلت")
			continue
		}
		e.refreshFingerprint(project, dir, rel)
	}
	if len(bad) > 0 {
		return strings.Join(bad, "\n")
	}
	return ""
}

// StartRepair: التشخيص الأول (صفر نداءات موديل لو المشروع سليم)، وبعدها حلقة إصلاح
// بسقف RepairMaxAttempts في الخلفية. بترجّع التشخيص فورًا عشان الشاشة تعرضه.
func (e *Engine) StartRepair(project string) (RepairDiagnosis, error) {
	dir := e.projDir(project)
	if !isDir(dir) {
		return RepairDiagnosis{}, errors.New("المشروع «" + project + "» مش موجود في مجلد المشاريع")
	}
	d, err := e.DiagnoseRepair(project)
	if err != nil {
		return d, err
	}
	switch d.Status {
	case "healthy":
		e.emit(project, "info", "الإصلاح", "", 0, d.Message)
		return d, nil
	case "unknown":
		e.emit(project, "info", "الإصلاح", "", 0, d.Message)
		return d, errors.New(d.Message)
	}
	e.mu.Lock()
	if r := e.runs[project]; r != nil {
		r.mu.Lock()
		busy := r.st.Status == "running" || r.st.Status == "waiting" || r.st.Status == "paused"
		r.mu.Unlock()
		if busy {
			e.mu.Unlock()
			return d, errors.New("المشروع ده شغال بالفعل")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: project, Status: "running"}}
	e.runs[project] = r
	e.mu.Unlock()
	e.emit(project, "start", "الإصلاح", "", 0, d.Message)
	e.loops.Add(1)
	go func() {
		defer e.loops.Done()
		e.repairRun(ctx, r, project, dir, d)
	}()
	return d, nil
}

// repairRun: الحلقة نفسها — كل محاولة بتاخد رد الموديل، بتكتبه، وبتعيد الفحوصات
// الحقيقية. بترجّع التشخيص النهائي وعدد المحاولات والملفات اللي اتغيّرت، عشان
// الحارس يقدر يكتب تقرير من غير ما يقرا اللوج.
func (e *Engine) repairRun(ctx context.Context, r *Run, project, dir string, d RepairDiagnosis) (RepairDiagnosis, int, []string) {
	feedback := ""
	attempts := 0
	var changed []string
	for attempt := 1; attempt <= RepairMaxAttempts; attempt++ {
		if ctx.Err() != nil {
			e.emit(project, "info", "الإصلاح", "", 0, "الإصلاح اتوقف. اللي اتصلح لحد دلوقتي محفوظ.")
			r.set(func(st *RunState) { st.Status = "stopped" })
			return d, attempts, changed
		}
		line := repairAttemptLine(attempt)
		e.emit(project, "info", "الإصلاح", "", 0, line)
		// العدّاد مرة واحدة في السطر: Attempt سايب صفر لأن الصفحة بتحوّله لـ«محاولة N»
		// لوحده، والنص هنا فيه «من ٦» كمان.
		r.set(func(st *RunState) { st.Text = "إصلاح — " + line })
		attempts = attempt
		out, cerr := e.call(ctx, r, project, "المصلح", "", 0, []Msg{
			{"system", builderSystem},
			{"user", repairPrompt(d, dir, feedback)},
		})
		if cerr != nil {
			feedback = "نداء الموديل فشل: " + cerr.Error()
			e.emit(project, "error", "الإصلاح", "", 0, firstLine(feedback))
			continue
		}
		files := parseFiles(out)
		if len(files) == 0 {
			feedback = "ردك مفيهوش ولا ملف بالشكل المطلوب (=== FILE: path === ... === END ===)."
			e.emit(project, "error", "الإصلاح", "", 0, firstLine(feedback))
			continue
		}
		if bad := e.writeRepairFiles(project, dir, files); bad != "" {
			feedback = bad
			e.emit(project, "error", "الإصلاح", "", 0, firstLine(bad))
			continue
		}
		names := make([]string, 0, len(files))
		for _, f := range files {
			names = append(names, f.Path)
			changed = append(changed, f.Path)
		}
		e.emit(project, "write", "الإصلاح", "", 0, "كتب: "+strings.Join(names, ", "))
		d2, derr := e.DiagnoseRepair(project)
		if derr != nil {
			feedback = derr.Error()
			continue
		}
		d = d2
		if d.Status == "healthy" {
			e.emit(project, "info", "الإصلاح", "", 0,
				"المشروع بقى سليم بعد المحاولة "+arabicDigits(attempt)+" من "+arabicDigits(RepairMaxAttempts))
			r.set(func(st *RunState) { st.Status = "done" })
			return d, attempts, changed
		}
		feedback = d.Message
		e.emit(project, "info", "الإصلاح", "", 0, "لسه أحمر: "+d.Message)
	}
	e.emit(project, "error", "الإصلاح", "", 0, repairCapMessage(d))
	r.set(func(st *RunState) { st.Status = "failed" })
	return d, attempts, changed
}

// RepairProjectSync: إصلاح متزامن — بيستخدمه الحارس عشان يعرف النتيجة قبل ما يكتب
// تقريره. بيرجّع التشخيص النهائي وعدد المحاولات والملفات اللي اتغيّرت.
func (e *Engine) RepairProjectSync(ctx context.Context, project string) (RepairDiagnosis, int, []string, error) {
	dir := e.projDir(project)
	if !isDir(dir) {
		return RepairDiagnosis{}, 0, nil, errors.New("المشروع «" + project + "» مش موجود في مجلد المشاريع")
	}
	d, err := e.DiagnoseRepair(project)
	if err != nil {
		return d, 0, nil, err
	}
	if d.Status != "red" {
		return d, 0, nil, nil
	}
	e.mu.Lock()
	busy := false
	if cur := e.runs[project]; cur != nil {
		cur.mu.Lock()
		busy = cur.st.Status == "running" || cur.st.Status == "waiting" || cur.st.Status == "paused"
		cur.mu.Unlock()
	}
	e.mu.Unlock()
	if busy {
		return d, 0, nil, errors.New("المشروع ده شغال بالفعل")
	}
	ctx2, cancel := context.WithCancel(ctx)
	defer cancel()
	r := &Run{eng: e, cancel: cancel, st: RunState{Project: project, Status: "running"}}
	final, attempts, changed := e.repairRun(ctx2, r, project, dir, d)
	return final, attempts, changed, nil
}
