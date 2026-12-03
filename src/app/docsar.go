package app

// Arabic in-app documentation: one catalogue that says, for every feature the
// features hub lists, what it does, which endpoint to call and a worked example
// the owner can copy. The features and endpoints come from featureCatalog()
// (features_ui.go), so this file keeps no second list of features. Only the
// example for each feature is written here, and the tests prove that every
// example points at a route this binary really serves.
//
// Served on /api/docs/ar. The page that shows it is separate.
//
// The merge step adds one line where the other register functions are called
// (extras.go): g.registerDocsAr(mux)

import (
	"net/http"
	"net/url"
	"sort"
	"strings"
)

// docSpec is the worked example for one feature card (matched by featureCard.Key).
type docSpec struct {
	Method string            // GET or POST
	Path   string            // must be one of the card's paths
	Query  map[string]string // query string values (encoded when the example is built)
	Body   string            // JSON body for POST examples
	Tip    string            // extra advice in Arabic, optional
}

// docSpecs holds one example per feature key in featureCatalog().
var docSpecs = map[string]docSpec{
	"stuck": {Method: "POST", Path: "/api/stuck/check",
		Body: `{"steps":[{"action":"write_file","target":"app.js","error":"syntax error"},{"action":"write_file","target":"app.js","error":"syntax error"},{"action":"write_file","target":"app.js","error":"syntax error"}]}`,
		Tip:  "ابعت آخر الخطوات، والرد بيقولك ok أو stuck. /api/stuck/status بيعرض الحالة الحالية."},
	"archsplit": {Method: "POST", Path: "/api/archsplit/plan",
		Body: `{"task":"اعمل صفحة تسجيل دخول بسيطة"}`,
		Tip:  "/api/archsplit/status بيقولك مين المهندس ومين المحرر دلوقتي."},
	"teamroles": {Method: "GET", Path: "/api/teamroles", Query: map[string]string{"project": "demo"},
		Tip: "غيّر demo لاسم مشروعك. لحفظ أدوار جديدة ابعت POST بنفس الرابط وJSON فيه roles."},
	"roles": {Method: "GET", Path: "/api/roles",
		Tip: "بيعرض الصلاحيات المحفوظة. للفحص: /api/roles/check?role=reviewer&action=write&path=src/a.go"},
	"autoapprove": {Method: "GET", Path: "/api/autoapprove",
		Tip: "بيعرض القواعد. للفحص: /api/autoapprove/check?kind=write_file&detail=src/a.go&files=1. للحفظ: POST بـ {\"enabled\":{\"write_file\":true},\"max_files\":5}"},
	"triggers": {Method: "GET", Path: "/api/triggers",
		Tip: "أي مشغّل جديد بيتعمل متوقف لحد ما تفعّله. /api/triggers/fire بيشغّل حدث يدويًا (POST بـ kind وkey)."},
	"recipes": {Method: "GET", Path: "/api/recipes",
		Tip: "لتشغيل وصفة محفوظة: POST على /api/recipes/run بـ {\"name\":\"اسم-الوصفة\"}."},
	"parallel": {Method: "GET", Path: "/api/parallel/status",
		Tip: "للبدء: POST على /api/parallel/start بـ {\"projects\":[\"demo\",\"demo2\"],\"limit\":2}. الحد الأقصى من 1 لـ 4."},
	"chatsearch": {Method: "GET", Path: "/api/search/chat", Query: map[string]string{"q": "تسجيل الدخول", "limit": "10"}},
	"doctext": {Method: "GET", Path: "/api/doctext", Query: map[string]string{"path": `C:\Users\me\Documents\report.docx`},
		Tip: "غيّر المسار لمسار الملف عندك. /api/doctext/status بيقولك الصيغ المدعومة."},
	"repopack": {Method: "GET", Path: "/api/repopack", Query: map[string]string{"project": "demo", "save": "1"},
		Tip: "save=1 بيحفظ الملف المجمّع في مجلد البيانات. من غيره بيرجع الناتج بس."},
	"semsearch": {Method: "GET", Path: "/api/semsearch", Query: map[string]string{"project": "demo", "q": "فين بيتم تسجيل الدخول"},
		Tip: "لو غيّرت ملفات كتير، شغّل /api/semsearch/reindex الأول."},
	"docslookup": {Method: "GET", Path: "/api/docslookup", Query: map[string]string{"library": "react"},
		Tip: "مقفول افتراضيًا. بيشتغل بس بعد ما تسمح بيه من الإعدادات."},
	"websearch": {Method: "GET", Path: "/api/websearch", Query: map[string]string{"q": "golang http server timeout"},
		Tip: "مقفول افتراضيًا. شوف /api/websearch/status قبل ما تجرب."},
	"selfreview": {Method: "GET", Path: "/api/selfreview", Query: map[string]string{"project": "demo"},
		Tip: "من غير project بيراجع كود البرنامج نفسه لو المصدر موجود. /api/selfreview/history بيعرض المراجعات السابقة."},
	"evals": {Method: "GET", Path: "/api/evals",
		Tip: "بيعرض آخر التشغيلات. للتشغيل: POST على /api/evals/run بـ suite فيها models وcases."},
	"lintgate": {Method: "GET", Path: "/api/lintgate", Query: map[string]string{"project": "demo"}},
	"patterns": {Method: "GET", Path: "/api/patterns/scan", Query: map[string]string{"project": "demo"},
		Tip: "/api/patterns/rules بيعرض كل القواعد اللي بيفحص بيها."},
	"structural": {Method: "GET", Path: "/api/structural", Query: map[string]string{"project": "demo", "pattern": "fmt.Println($$$ARGS)"},
		Tip: "$X بتطابق تعبير واحد و$$$ARGS بتطابق مجموعة تعبيرات."},
	"insights": {Method: "GET", Path: "/api/lessons",
		Tip: "/api/insights بيعرض ملخص الدروس."},
	"accounts": {Method: "GET", Path: "/api/usage/today",
		Tip: "لفحص كل المفاتيح مرة واحدة: POST على /api/accounts/check-all (بيتصل بالمزودين فعلًا)."},
	"queue": {Method: "GET", Path: "/api/queue/status",
		Tip: "/api/queue/summary بيعرض ملخص الطلبات."},
	"bench": {Method: "POST", Path: "/api/ab/run",
		Body: `{"project":"demo","prompt":"اشرح الفرق بين slice وarray في Go","model_a":"اسم-الموديل-الأول","model_b":"اسم-الموديل-التاني"}`,
		Tip:  "الأسماء اللي في model_a وmodel_b لازم تكون موديلات عندك. القائمة في /api/ab/models."},
	"marketing": {Method: "GET", Path: "/api/marketing/stats", Query: map[string]string{"project": "demo"},
		Tip: "فحص SEO لملفات HTML في المشروع: /api/marketing/seo?project=demo"},
	"github": {Method: "GET", Path: "/api/github/status",
		Tip: "للاستيراد: POST على /api/github/import بـ {\"repo\":\"owner/name\",\"project\":\"demo\"}. للتصدير: /api/github/export بـ repo وproject."},
	"owner": {Method: "GET", Path: "/api/owner/status",
		Tip: "التسجيل (POST على /api/owner/register) بيظهر العبارة مرة واحدة بس، اكتبها وخزنها."},
	"skills": {Method: "GET", Path: "/api/skills/library",
		Tip: "تقرير الخطر: /api/skills/risk-report"},
	"gateway": {Method: "GET", Path: "/api/gateway/status",
		Tip: "المفتاح مابيتطبعش أبدًا. لضبط مفتاح: POST على /api/gateway/key بـ {\"key\":\"8 حروف على الأقل\"}."},
	"update": {Method: "GET", Path: "/api/update/check",
		Tip: "الرجوع للنسخة القديمة: POST على /api/update/rollback وبيعيد تشغيل البرنامج."},
}

// docEntry is one documented feature in the response.
type docEntry struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	What        string   `json:"what"`
	Method      string   `json:"method"`
	Endpoint    string   `json:"endpoint"`
	Paths       []string `json:"paths"`
	State       string   `json:"state"`
	Example     string   `json:"example"`      // PowerShell
	ExampleCurl string   `json:"example_curl"` // curl (bash, Git Bash, WSL)
	Tip         string   `json:"tip,omitempty"`
}

type docGroup struct {
	Name    string     `json:"name"`
	Entries []docEntry `json:"entries"`
}

// docsArHost picks the address the examples use: the one the request came in on.
func docsArHost(r *http.Request) string {
	h := strings.TrimSpace(r.Host)
	if h == "" || strings.ContainsAny(h, " /\\\"'`$;&|<>") {
		h = "127.0.0.1:8787"
	}
	return "http://" + h
}

// docsURL builds the full URL of an example, with the query encoded.
func docsURL(base string, s docSpec) string {
	u := base + s.Path
	if len(s.Query) > 0 {
		keys := make([]string, 0, len(s.Query))
		for k := range s.Query {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		v := url.Values{}
		for _, k := range keys {
			v.Set(k, s.Query[k])
		}
		u += "?" + v.Encode()
	}
	return u
}

// docsExamples renders the PowerShell and curl forms of one example.
func docsExamples(base string, s docSpec) (ps, curl string) {
	u := docsURL(base, s)
	if s.Method == "POST" {
		body := s.Body
		if body == "" {
			ps = `Invoke-RestMethod -Method Post -Uri "` + u + `"`
			curl = `curl -X POST "` + u + `"`
			return
		}
		ps = `Invoke-RestMethod -Method Post -Uri "` + u + `" -ContentType "application/json" -Body '` + body + `'`
		curl = `curl -X POST "` + u + `" -H "Content-Type: application/json" -d '` + body + `'`
		return
	}
	ps = `Invoke-RestMethod "` + u + `"`
	curl = `curl "` + u + `"`
	return
}

// docsCatalog builds the Arabic documentation from the features hub catalogue.
// A card with no example is left out of the output, and the test fails on it,
// so a new feature cannot ship undocumented without somebody noticing.
func docsCatalog(base string) []docGroup {
	var out []docGroup
	for _, grp := range featureCatalog() {
		dg := docGroup{Name: grp.Name}
		for _, c := range grp.Cards {
			s, ok := docSpecs[c.Key]
			if !ok {
				continue
			}
			ps, cu := docsExamples(base, s)
			dg.Entries = append(dg.Entries, docEntry{
				Key: c.Key, Name: c.Title, What: c.Desc,
				Method: s.Method, Endpoint: s.Path, Paths: c.Paths, State: c.Note,
				Example: ps, ExampleCurl: cu, Tip: s.Tip,
			})
		}
		if len(dg.Entries) > 0 {
			out = append(out, dg)
		}
	}
	return out
}

// registerDocsAr serves the catalogue: GET /api/docs/ar, or /api/docs/ar?key=stuck
// for a single feature.
func (g *Gateway) registerDocsAr(mux *http.ServeMux) {
	g.regAPI(mux, "/api/docs/ar", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeErr(w, 405, "GET بس")
			return
		}
		groups := docsCatalog(docsArHost(r))
		if key := strings.TrimSpace(r.URL.Query().Get("key")); key != "" {
			for _, dg := range groups {
				for _, e := range dg.Entries {
					if e.Key == key {
						jsonOut(w, map[string]any{"ok": true, "lang": "ar", "entry": e})
						return
					}
				}
			}
			writeErr(w, 404, "الميزة "+key+" مش موجودة في التوثيق. شوف القائمة الكاملة في /api/docs/ar")
			return
		}
		n := 0
		for _, dg := range groups {
			n += len(dg.Entries)
		}
		jsonOut(w, map[string]any{
			"ok": true, "lang": "ar", "count": n, "groups": groups,
			"note": "غيّر demo في الأمثلة لاسم مشروعك. أمثلة PowerShell تشتغل في PowerShell 7، وأمثلة curl في Git Bash أو WSL.",
		})
	})
}
