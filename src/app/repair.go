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
	"errors"
	"fmt"
	"net/http"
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
