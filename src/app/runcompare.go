package app

// C29: compare two runs side by side: how much each finished, how many events,
// and which one went better. Numbers come from the memory ledger, not a guess.

import (
	"net/http"
)

type scRunSummary struct {
	Label    string `json:"label"`
	Project  string `json:"project"`
	Accepted int    `json:"accepted"`
	Total    int    `json:"total"`
	Events   int    `json:"events"`
	Failures int    `json:"failures"`
}

type scRunDiff struct {
	A             scRunSummary `json:"a"`
	B             scRunSummary `json:"b"`
	AcceptedDelta int          `json:"accepted_delta"`
	EventDelta    int          `json:"event_delta"`
	FailDelta     int          `json:"fail_delta"`
	Better        string       `json:"better"`
	Summary       string       `json:"summary"`
}

func scPct(part, whole int) int {
	if whole <= 0 {
		return 0
	}
	return part * 100 / whole
}

// scCompareRuns compares two run summaries and names the better one.
func scCompareRuns(a, b scRunSummary) scRunDiff {
	d := scRunDiff{A: a, B: b}
	d.AcceptedDelta = a.Accepted - b.Accepted
	d.EventDelta = a.Events - b.Events
	d.FailDelta = a.Failures - b.Failures
	switch {
	case a.Accepted == b.Accepted && a.Failures == b.Failures:
		d.Better = "equal"
		d.Summary = "التشغيلين وصلوا لنفس النتيجة تقريبا"
	case a.Accepted > b.Accepted:
		d.Better = "a"
	case b.Accepted > a.Accepted:
		d.Better = "b"
	case a.Failures < b.Failures:
		d.Better = "a"
	default:
		d.Better = "b"
	}
	if d.Summary == "" {
		win, lose := a, b
		if d.Better == "b" {
			win, lose = b, a
		}
		d.Summary = win.Label + " أنجز " + scItoa(win.Accepted) + " نقطة من " + scItoa(win.Total) +
			"، و" + lose.Label + " أنجز " + scItoa(lose.Accepted) + " من " + scItoa(lose.Total)
	}
	return d
}

// scSummarizeProject reads the ledger and event counts of one project.
func (g *Gateway) scSummarizeProject(label, project string) scRunSummary {
	s := scRunSummary{Label: label, Project: project}
	if g.Mem == nil {
		return s
	}
	if acc, total, err := g.Mem.Progress(project); err == nil {
		s.Accepted, s.Total = acc, total
	}
	row := g.Mem.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN kind='error' OR kind='fail' THEN 1 ELSE 0 END),0) FROM events WHERE project=?`, project)
	_ = row.Scan(&s.Events, &s.Failures)
	return s
}

func (g *Gateway) handleRunCompare(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		jsonOut(w, map[string]any{"ok": true, "hint": "ابعت اسم مشروعين في POST وهقارن التشغيلين بالأرقام."})
		return
	}
	var in struct {
		ProjectA string `json:"project_a"`
		ProjectB string `json:"project_b"`
		LabelA   string `json:"label_a"`
		LabelB   string `json:"label_b"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	if !scValidProject(in.ProjectA) || !scValidProject(in.ProjectB) {
		writeErr(w, 400, "اسم مشروع غير سليم")
		return
	}
	la, lb := in.LabelA, in.LabelB
	if la == "" {
		la = in.ProjectA
	}
	if lb == "" {
		lb = in.ProjectB
	}
	a := g.scSummarizeProject(la, in.ProjectA)
	b := g.scSummarizeProject(lb, in.ProjectB)
	diff := scCompareRuns(a, b)
	out := map[string]any{"ok": true, "diff": diff}
	if a.Total == 0 && b.Total == 0 {
		out["hint"] = "مفيش خطة مسجلة للمشروعين، فالمقارنة مبنية على عدد الأحداث بس."
	}
	jsonOut(w, out)
}
