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
	if m == nil || m.DB == nil {
		return
	}
	m.DB.Exec(`INSERT INTO pageviews(project,path,ts,kind) VALUES(?,?,?,?)`, project, path, time.Now().Format(time.RFC3339), kind)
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
		jsonOut(w, map[string]any{
			"pages":        views,
			"never_viewed": never,
			"total_views":  total,
			"downloads":    downloads,
			"note":         "إحصائيات حقيقية من سيرفر البرنامج نفسه (صفحات المعاينة). حضورك على جوجل والسوشيال محتاج حساباتك، دي مراحل جاية بموافقتك.",
		})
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
