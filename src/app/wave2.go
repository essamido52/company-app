package app

// Wave 2 approved features: satisfaction feedback, consumption estimate, and
// the weekly digest. All computed from real data (memory ledger + request
// logs), never from canned numbers.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ---- satisfaction feedback (learns Mo's taste over time) ----

type feedbackEntry struct {
	Time    string `json:"time"`
	Project string `json:"project"`
	Rating  int    `json:"rating"` // 1..5
	Note    string `json:"note,omitempty"`
	// 138: which model answered the last thing in this project when the owner rated it.
	// The rating is what the owner felt about that answer, so it is recorded with the
	// model that produced it, and the router reads the average back as a tiebreaker.
	Model string `json:"model,omitempty"`
}

// modelTaste turns the owner's own ratings into a small preference per model, from -1
// (he keeps rating it badly) to +1 (he keeps rating it well). A model needs at least two
// ratings before it is allowed to move anything, so one moody click changes nothing.
func (g *Gateway) modelTaste() map[string]float64 {
	out := map[string]float64{}
	b, err := os.ReadFile(filepath.Join(g.P.Data(), "feedback.jsonl"))
	if err != nil {
		return out
	}
	sum := map[string]int{}
	n := map[string]int{}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		var e feedbackEntry
		if json.Unmarshal([]byte(line), &e) != nil || e.Model == "" || e.Rating < 1 || e.Rating > 5 {
			continue
		}
		sum[e.Model] += e.Rating
		n[e.Model]++
	}
	for m, c := range n {
		if c < 2 {
			continue
		}
		out[m] = (float64(sum[m])/float64(c) - 3) / 2
	}
	return out
}

func (g *Gateway) handleFeedback(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		var in feedbackEntry
		if !readJSONBody(w, r, &in) {
			return
		}
		if in.Rating < 1 || in.Rating > 5 {
			writeErr(w, 400, "التقييم من 1 لـ 5")
			return
		}
		in.Time = g.now().Format("2006-01-02 15:04:05")
		if in.Model == "" { // which model answered last in this project, from the real call log
			for _, c := range g.recentCalls() {
				if c.Model != "" && (in.Project == "" || c.Project == in.Project) {
					in.Model = c.Model
					break
				}
			}
		}
		b, _ := json.Marshal(in)
		os.MkdirAll(g.P.Data(), 0o755)
		f, err := os.OpenFile(filepath.Join(g.P.Data(), "feedback.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		f.Write(append(b, '\n'))
		f.Close()
		g.logDecision("feedback", "تقييم "+strconv.Itoa(in.Rating)+"/5 لمشروع "+in.Project, in.Note)
		jsonOut(w, map[string]string{"ok": "شكرا، التقييم اتسجل"})
		return
	}
	// GET: list + average, optionally per project
	proj := r.URL.Query().Get("project")
	var items []feedbackEntry
	if b, err := os.ReadFile(filepath.Join(g.P.Data(), "feedback.jsonl")); err == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			if line == "" {
				continue
			}
			var e feedbackEntry
			if json.Unmarshal([]byte(line), &e) == nil && (proj == "" || e.Project == proj) {
				items = append(items, e)
			}
		}
	}
	sum := 0
	for _, e := range items {
		sum += e.Rating
	}
	avg := 0.0
	if len(items) > 0 {
		avg = float64(sum) / float64(len(items))
	}
	if len(items) > 50 {
		items = items[len(items)-50:]
	}
	jsonOut(w, map[string]any{"items": items, "count": len(items), "average": avg})
}

// ---- consumption estimate before a run (from real per-item costs) ----

func (g *Gateway) handlePlanEstimate(w http.ResponseWriter, r *http.Request) {
	proj := r.URL.Query().Get("project")
	out := map[string]any{"project": proj}
	if proj == "" || g.Mem == nil {
		out["error"] = "اختار مشروع"
		jsonOut(w, out)
		return
	}
	accepted, total, err := g.Mem.Progress(proj)
	if err != nil || total == 0 {
		out["error"] = "مفيش خطة للمشروع ده لسه"
		jsonOut(w, out)
		return
	}
	remaining := total - accepted
	// real cost per item: requests logged today+ / items accepted overall.
	// Fallback while data is thin: 3 requests per item (spec, build, review).
	perItem := 3.0
	reqToday := 0
	for range g.readRecentLogs(3) {
		reqToday++
	}
	if accepted > 0 && reqToday > 0 {
		perItem = float64(reqToday) / float64(accepted)
		if perItem < 1 {
			perItem = 1
		}
	}
	est := int(float64(remaining)*perItem + 0.5)
	out["remaining_items"] = remaining
	out["accepted_items"] = accepted
	out["total_items"] = total
	out["per_item_requests"] = perItem
	out["estimated_requests"] = est
	note := "الخطة فاضل فيها " + strconv.Itoa(remaining) + " نقطة، محتاجة حوالي " + strconv.Itoa(est) + " طلب"
	if accepted == 0 {
		note += " (تقدير مبدئي ٣ طلبات للنقطة، هيتدقق من شغلك الحقيقي)"
	} else {
		note += " (محسوب من متوسط شغلك الحقيقي: " + fmt.Sprintf("%.1f", perItem) + " طلب للنقطة)"
	}
	out["note"] = note
	jsonOut(w, out)
}

// ---- weekly digest (7 days of real logs + decisions) ----

func (g *Gateway) handleWeeklyReport(w http.ResponseWriter, r *http.Request) {
	entries := g.readRecentLogs(7)
	dayReq := map[string]int{}
	dayOK := map[string]int{}
	provReq := map[string]int{}
	reasonCount := map[string]int{}
	for _, e := range entries {
		day := e.Time[:10]
		dayReq[day]++
		if e.Result == "ok" {
			dayOK[day]++
		}
		for _, a := range e.Attempts {
			provReq[a.Provider]++
			if a.Status != 200 && a.Reason != "" {
				reasonCount[a.Provider+"/"+a.Reason]++
			}
		}
	}
	var b strings.Builder
	b.WriteString("# ملخص الأسبوع (آخر ٧ أيام)\n\n")
	total := len(entries)
	ok := 0
	for _, d := range dayOK {
		ok += d
	}
	b.WriteString("إجمالي الطلبات: " + strconv.Itoa(total) + "، الناجحة: " + strconv.Itoa(ok) + "\n\n## لكل يوم\n")
	for d := 6; d >= 0; d-- {
		day := g.now().AddDate(0, 0, -d).Format("2006-01-02")
		if dayReq[day] > 0 {
			b.WriteString("- " + day + ": " + strconv.Itoa(dayReq[day]) + " طلب، " + strconv.Itoa(dayOK[day]) + " ناجح\n")
		}
	}
	b.WriteString("\n## لكل مزود\n")
	for p, n := range provReq {
		b.WriteString("- " + p + ": " + strconv.Itoa(n) + " محاولة\n")
	}
	if len(reasonCount) > 0 {
		b.WriteString("\n## أكتر أسباب الفشل تكرارا (مرشحة تبقى قواعد)\n")
		for k, n := range reasonCount {
			if n >= 2 {
				b.WriteString("- " + k + ": " + strconv.Itoa(n) + " مرة\n")
			}
		}
	}
	day := g.now().Format("2006-01-02")
	os.MkdirAll(filepath.Join(g.P.Data(), "reports"), 0o755)
	p := filepath.Join(g.P.Data(), "reports", "week-"+day+".md")
	os.WriteFile(p, []byte(b.String()), 0o644)
	jsonOut(w, map[string]any{"path": p, "content": b.String(), "requests": total, "ok": ok})
}

func (g *Gateway) registerWave2(mux *http.ServeMux) {
	g.regAPI(mux, "/api/feedback", g.handleFeedback)
	g.regAPI(mux, "/api/plan/estimate", g.handlePlanEstimate)
	g.regAPI(mux, "/api/report/weekly", g.handleWeeklyReport)
}
