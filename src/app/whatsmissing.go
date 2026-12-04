package app

// A18 (group 2 #21): "what you are missing" on the home page. Every hint is
// computed from live state (accounts, projects, spec, plan, runs, budget,
// pins, sounds, shortcuts, update source): the program names something it can
// already do that the owner has not used yet. No fake or demo items.

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type missingItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Why   string `json:"why"`
	Page  string `json:"page"`
}

func (g *Gateway) whatsMissing() []missingItem {
	var out []missingItem
	add := func(id, title, why, page string) {
		out = append(out, missingItem{ID: id, Title: title, Why: why, Page: page})
	}
	if len(g.Accounts) == 0 {
		add("accounts", "ضيف حساب أو مفتاح", "مفيش أي مزود متوصل، فمفيش موديل يشتغل", "prov")
		return out
	}
	ents, _ := os.ReadDir(filepath.Join(g.P.Root, "projects"))
	var projects []string
	for _, d := range ents {
		if d.IsDir() && projectNameRe.MatchString(d.Name()) && !strings.HasPrefix(d.Name(), "selftest-") {
			projects = append(projects, d.Name())
		}
	}
	if len(projects) == 0 {
		add("project", "اعمل أول مشروع", "الحسابات جاهزة، باقي تحكي فكرة أول مشروع للشركة", "chat")
		return out
	}
	for _, p := range projects {
		dir := filepath.Join(g.P.Root, "projects", p)
		sp, err := os.ReadFile(filepath.Join(dir, "SPEC.md"))
		if err != nil {
			add("spec:"+p, "اكتب مواصفات "+p, "المشروع لسه مفيهوش مواصفات، والشغل بيبدأ منها", "chat")
			return out
		}
		if !specApproved(dir, sp) {
			add("approve:"+p, "وافق على مواصفات "+p, "المواصفات جاهزة ومستنية موافقتك عشان التشغيل يبدأ", "chat")
			return out
		}
	}
	if g.Mem != nil {
		allHavePlan := true
		for _, p := range projects {
			if items, err := g.Mem.Ledger(p); err != nil || len(items) == 0 {
				allHavePlan = false
				add("plan:"+p, "اعمل خطة "+p, "المواصفات متوافق عليها، باقي الخطة بالنقاط", "plan")
				break
			}
		}
		if allHavePlan {
			ranSomething := false
			for _, p := range projects {
				var n int
				if g.Mem.DB.QueryRow(`SELECT COUNT(*) FROM events WHERE project=?`, p).Scan(&n) == nil && n > 0 {
					ranSomething = true
				}
			}
			if !ranSomething {
				add("run", "ابدأ أول تشغيل", "الخطة جاهزة، والبرنامج بيبني ويفحص ويراجع لوحده", "run")
			}
		}
	}
	if s := g.quotaS(); s != nil {
		s.mu.Lock()
		n := len(s.rules)
		s.mu.Unlock()
		if n == 0 {
			add("quota", "حدد ميزانية لمشروع", "تقدر تقيّد عدد الطلبات أو التوكنز لكل مشروع في اليوم", "run")
		}
	}
	if len(g.scLoadPins()) == 0 {
		add("pins", "جرّب تثبيت الرسايل", "أي رسالة مهمة في الشات تقدر تثبتها بـ📌 وترجع لها بضغطة", "chat")
	}
	var snd sdSoundCfg
	readJSON(filepath.Join(g.P.Data(), "sounds.json"), &snd)
	if !snd.OnDone && !snd.OnError {
		add("sounds", "فعّل أصوات التنبيه", "البرنامج يقدر يطلع صوت لما الشغل يخلص أو يحصل خطأ", "set")
	}
	over := map[string]string{}
	readJSON(filepath.Join(g.P.Data(), "shortcuts.json"), &over)
	if len(over) == 0 {
		add("shortcuts", "ظبط الاختصارات على مزاجك", "كل اختصار في البرنامج يتغيّر من الإعدادات", "set")
	}
	if cfg := g.loadUpdateCfg(); cfg.Repo == "" {
		add("update", "حدد مصدر التحديث", "من غيره البرنامج مش هيعرف يحدّث نفسه لما تطلع نسخة جديدة", "set")
	}
	if len(out) > 8 {
		out = out[:8]
	}
	return out
}

func (g *Gateway) registerWhatsMissing(mux *http.ServeMux) {
	g.regAPI(mux, "/api/whats-missing", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]any{"ok": true, "missing": g.whatsMissing()})
	})
}
