package app

// A18 (group 1 #9, group 4 #9 in the build order): a health verdict per
// project, computed from live state only: does the spec exist and is it
// approved, does the plan exist and how far is it, did anything run, did
// items fail. The verdict is one word plus the reasons, so the owner sees why.

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type projectHealth struct {
	Project  string   `json:"project"`
	Verdict  string   `json:"verdict"`
	Reasons  []string `json:"reasons"`
	Total    int      `json:"total"`
	Accepted int      `json:"accepted"`
	Failed   int      `json:"failed"`
	Events   int      `json:"events"`
}

func (g *Gateway) projectHealth(project string) projectHealth {
	h := projectHealth{Project: project, Verdict: "سليم"}
	dir := g.projectPath(project)
	sp, err := os.ReadFile(filepath.Join(dir, "SPEC.md"))
	if err != nil {
		h.Verdict = "محتاج مواصفات"
		h.Reasons = append(h.Reasons, "المشروع لسه مفيهوش مواصفات")
		return h
	}
	if !specApproved(dir, sp) {
		h.Verdict = "مستني موافقتك"
		h.Reasons = append(h.Reasons, "المواصفات مكتوبة بس لسه مستنية موافقتك")
		return h
	}
	if g.Mem != nil {
		items, _ := g.Mem.Ledger(project)
		h.Total = len(items)
		for _, it := range items {
			if it.Status == "accepted" {
				h.Accepted++
			}
			if it.Status == "failed" || it.Status == "rejected" {
				h.Failed++
			}
		}
		if len(items) == 0 {
			h.Verdict = "محتاج خطة"
			h.Reasons = append(h.Reasons, "المواصفات متوافق عليها، باقي الخطة بالنقاط")
			return h
		}
		var n int
		if g.Mem.DB.QueryRow(`SELECT COUNT(*) FROM events WHERE project=?`, project).Scan(&n) == nil {
			h.Events = n
		}
		if n == 0 {
			h.Verdict = "ماشتغلش لسه"
			h.Reasons = append(h.Reasons, "الخطة جاهزة بس مفيش تشغيل حصل")
			return h
		}
		if h.Failed > 0 {
			h.Verdict = "فيه نقاط فشلت"
			h.Reasons = append(h.Reasons, itoa(h.Failed)+" نقطة فشلت أو اترفضت وراجعها من صفحة الخطة")
		}
		if h.Accepted == h.Total && h.Total > 0 {
			h.Verdict = "مكتمل"
			h.Reasons = append(h.Reasons, "كل نقاط الخطة اتقبلت")
		}
		if h.Verdict == "سليم" {
			h.Reasons = append(h.Reasons, itoa(h.Accepted)+" من "+itoa(h.Total)+" نقطة اتقبلت والشغل ماشي")
		}
	}
	return h
}

func (g *Gateway) registerProjectHealth(mux *http.ServeMux) {
	g.regAPI(mux, "/api/project/health", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("project")
		if p != "" {
			if !g.okProject(w, p) {
				return
			}
			jsonOut(w, map[string]any{"ok": true, "health": g.projectHealth(p)})
			return
		}
		ents, _ := os.ReadDir(filepath.Join(g.P.Root, "projects"))
		out := []projectHealth{}
		for _, d := range ents {
			if d.IsDir() && projectNameRe.MatchString(d.Name()) && !strings.HasPrefix(d.Name(), "selftest-") {
				out = append(out, g.projectHealth(d.Name()))
			}
		}
		jsonOut(w, map[string]any{"ok": true, "projects": out})
	})
}
