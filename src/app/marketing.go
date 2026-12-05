package app

// Marketing module, phases 1-2: REAL local analytics for anything the app itself
// serves (preview page views, file downloads, pages nobody opened) and a real
// on-page SEO check of the generated HTML. Honest scope: this covers what the app
// hosts itself. External search presence (Search Console/Analytics) and social
// posting (Facebook/YouTube) need the user's own accounts and tokens: phases 3-4,
// waiting for his approval. Image/video generation uses only the gated media list.

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

func (m *Memory) LogView(project, path, kind string) {
	m.LogViewBy(project, path, kind, "")
}

// LogViewBy records a page view together with the visitor who made it, so the
// marketing numbers can tell views from visits (216). A visitor is a random id the
// served page keeps in localStorage: no IP, no cookie, no fingerprint.
func (m *Memory) LogViewBy(project, path, kind, visitor string) {
	if m == nil || m.DB == nil {
		return
	}
	m.DB.Exec(`INSERT INTO pageviews(project,path,ts,kind,visitor) VALUES(?,?,?,?,?)`, project, path, time.Now().Format(time.RFC3339), kind, visitor)
}

// LogScroll keeps the deepest point a visitor reached on a page.
func (m *Memory) LogScroll(project, path string, pct int, visitor string) {
	if m == nil || m.DB == nil {
		return
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	m.DB.Exec(`INSERT INTO scroll_stops(project,path,ts,pct,visitor) VALUES(?,?,?,?,?)`, project, path, time.Now().Format(time.RFC3339), pct, visitor)
}

type scrollStat struct {
	Path    string `json:"path"`
	Samples int    `json:"samples"`
	MaxPct  int    `json:"max_pct"`
	AvgPct  int    `json:"avg_pct"`
}

// ScrollStats says, per page, how far readers actually got: the deepest point and
// the average stopping point, from the page's own beacon.
func (m *Memory) ScrollStats(project string) []scrollStat {
	if m == nil || m.DB == nil {
		return nil
	}
	rows, err := m.DB.Query(`SELECT path, COUNT(*), MAX(pct), AVG(pct) FROM scroll_stops WHERE project=? GROUP BY path ORDER BY 2 DESC`, project)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []scrollStat
	for rows.Next() {
		var v scrollStat
		var avg float64
		rows.Scan(&v.Path, &v.Samples, &v.MaxPct, &avg)
		v.AvgPct = int(avg + 0.5)
		out = append(out, v)
	}
	return out
}

// Visits counts distinct visitors per project (empty visitor ids do not count).
func (m *Memory) Visits(project string) int {
	if m == nil || m.DB == nil {
		return 0
	}
	var n int
	m.DB.QueryRow(`SELECT COUNT(DISTINCT visitor) FROM pageviews WHERE project=? AND visitor IS NOT NULL AND visitor<>''`, project).Scan(&n)
	return n
}

type viewStat struct {
	Path  string `json:"path"`
	Views int    `json:"views"`
	Last  string `json:"last"`
	Kind  string `json:"kind"`
}

// ViewStats returns per-path view counts and last-view times for a project.
func (m *Memory) ViewStats(project string) []viewStat {
	rows, err := m.DB.Query(`SELECT path, kind, COUNT(*), MAX(ts) FROM pageviews WHERE project=? GROUP BY path, kind ORDER BY 3 DESC`, project)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []viewStat
	for rows.Next() {
		var v viewStat
		rows.Scan(&v.Path, &v.Kind, &v.Views, &v.Last)
		out = append(out, v)
	}
	return out
}

// projectHTMLFiles lists the served HTML pages of a project (for "never viewed").
func (g *Gateway) projectHTMLFiles(project string) []string {
	root := filepath.Join(g.P.Root, "projects", project)
	var out []string
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if info != nil && scLinkType(info.Mode()) { // never read through a symlink or junction
			return nil
		}
		if err != nil || info.IsDir() {
			if info != nil && info.IsDir() && (info.Name() == ".git" || info.Name() == "data") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(strings.ToLower(info.Name()), ".html") {
			if rel, err := filepath.Rel(root, p); err == nil {
				out = append(out, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	sort.Strings(out)
	return out
}

var (
	titleRe   = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	descRe    = regexp.MustCompile(`(?is)<meta[^>]+name=["']description["'][^>]*content=["']([^"']*)["']`)
	h1Re      = regexp.MustCompile(`(?is)<h1[\s>]`)
	imgTagRe  = regexp.MustCompile(`(?is)<img\b[^>]*>`)
	imgAltRe  = regexp.MustCompile(`(?is)\balt\s*=\s*["'][^"']+["']`)
	seoLangRe = regexp.MustCompile(`(?is)<html[^>]*\blang=["']`)
	vpRe      = regexp.MustCompile(`(?is)<meta[^>]+name=["']viewport["']`)
)

type seoReport struct {
	File   string   `json:"file"`
	Score  int      `json:"score"` // 0..100
	Issues []string `json:"issues"`
}

// seoCheckHTML runs real on-page SEO checks on one HTML document.
func seoCheckHTML(name string, b []byte) seoReport {
	s := string(b)
	rep := seoReport{File: name, Score: 100}
	dock := func(ok bool, pts int, issue string) {
		if !ok {
			rep.Score -= pts
			rep.Issues = append(rep.Issues, issue)
		}
	}
	t := titleRe.FindStringSubmatch(s)
	dock(t != nil && len(strings.TrimSpace(t[1])) >= 10, 20, "مفيش <title> أو قصير أوي (أقل من 10 حروف)")
	dock(descRe.MatchString(s), 20, "مفيش meta description")
	h1 := len(h1Re.FindAllString(s, -1))
	dock(h1 == 1, 15, "لازم يكون فيه h1 واحدة بالظبط (موجود "+fmt.Sprint(h1)+")")
	n := 0 // <img> tags without a real alt attribute (RE2 has no lookahead, so count by hand)
	for _, tag := range imgTagRe.FindAllString(s, -1) {
		if !imgAltRe.MatchString(tag) {
			n++
		}
	}
	dock(n == 0, 10, "فيه "+fmt.Sprint(n)+" صورة من غير alt")
	dock(seoLangRe.MatchString(s), 10, "وسم <html> مفيهوش lang")
	dock(vpRe.MatchString(s), 10, "مفيش meta viewport (الموبايل)")
	if rep.Score < 0 {
		rep.Score = 0
	}
	return rep
}

func (g *Gateway) seoProject(project string) []seoReport {
	var out []seoReport
	for _, f := range g.projectHTMLFiles(project) {
		b, err := os.ReadFile(filepath.Join(g.P.Root, "projects", project, filepath.FromSlash(f)))
		if err != nil {
			continue
		}
		out = append(out, seoCheckHTML(f, b))
	}
	return out
}

func (g *Gateway) registerMarketing(mux *http.ServeMux) {
	mux.HandleFunc("/api/mkt/youtube", g.handleYouTube)
	mux.HandleFunc("/api/mkt/scope", g.handleMktScope)
	mux.HandleFunc("/api/marketing/stats", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("project")
		if !g.okProject(w, p) {
			return
		}
		var views []viewStat
		if g.Mem != nil {
			views = g.Mem.ViewStats(p)
		}
		seen := map[string]bool{}
		downloads, total := 0, 0
		for _, v := range views {
			total += v.Views
			if v.Kind == "page" {
				seen[v.Path] = true
			} else {
				downloads += v.Views
			}
		}
		var never []string
		for _, f := range g.projectHTMLFiles(p) {
			if !seen[f] {
				never = append(never, f)
			}
		}
		visits, scroll := 0, []scrollStat(nil)
		if g.Mem != nil {
			visits = g.Mem.Visits(p)
			scroll = g.Mem.ScrollStats(p)
		}
		jsonOut(w, map[string]any{
			"pages":        views,
			"never_viewed": never,
			"total_views":  total,
			"visits":       visits,
			"scroll":       scroll,
			"downloads":    downloads,
			"note":         "إحصائيات حقيقية من سيرفر البرنامج نفسه (صفحات المعاينة). حضورك على جوجل والسوشيال محتاج حساباتك، دي مراحل جاية بموافقتك.",
		})
	})
	// 216: the served page reports itself: a random visitor id it keeps locally, and
	// the deepest point the reader reached. No IP, no cookie, no fingerprint.
	mux.HandleFunc("/api/mkt/beacon", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			writeErr(w, 405, "method")
			return
		}
		var in struct {
			Project string `json:"project"`
			Path    string `json:"path"`
			Pct     int    `json:"pct"`
			Visitor string `json:"visitor"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		if !projectNameRe.MatchString(in.Project) || g.Mem == nil {
			writeErr(w, 400, "مشروع غير سليم")
			return
		}
		if len(in.Path) > 300 {
			in.Path = in.Path[:300]
		}
		if len(in.Visitor) > 64 {
			in.Visitor = in.Visitor[:64]
		}
		g.Mem.LogViewBy(in.Project, in.Path, "page", in.Visitor)
		g.Mem.LogScroll(in.Project, in.Path, in.Pct, in.Visitor)
		jsonOut(w, map[string]string{"ok": "اتسجل"})
	})
	mux.HandleFunc("/api/marketing/seo", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("project")
		if !g.okProject(w, p) {
			return
		}
		jsonOut(w, map[string]any{
			"files": g.seoProject(p),
			"note":  "فحص on-page حقيقي على ملفات HTML المشروع: عنوان، وصف، h1، صور بدون alt، لغة، موبايل.",
		})
	})
}

// beaconScript is what the served page runs: one random id kept in localStorage, the
// deepest scroll point reached, and a send on the way out. It sends nothing but the
// project name, the page path, that percentage and the random id.
func (g *Gateway) beaconScript(project string) string {
	return fmt.Sprintf(`<script>(function(){try{var k='zx_v',v=localStorage.getItem(k);if(!v){v=Math.random().toString(36).slice(2)+Date.now().toString(36);localStorage.setItem(k,v)}var max=0;function calc(){var d=document.documentElement,h=(d.scrollHeight-window.innerHeight);max=Math.max(max,h>0?Math.min(100,Math.round(100*((window.scrollY||d.scrollTop)/h))):100)}function send(){try{var b=new Blob([JSON.stringify({project:%q,path:location.pathname,pct:max,visitor:v})],{type:'application/json'});navigator.sendBeacon('/api/mkt/beacon',b)}catch(e){}}calc();window.addEventListener('scroll',calc,{passive:true});window.addEventListener('pagehide',send);document.addEventListener('visibilitychange',function(){if(document.visibilityState==='hidden')send()})}catch(e){}})()</script>`, project)
}
