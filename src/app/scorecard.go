package app

// Honest scorecard: real numbers only. Gate count comes from GateCount(), the endpoint
// count from the routes the router actually registered (g.apiRoutes), and each feature's
// state from the catalog in features_ui.go checked against those routes and a live
// read-only probe. Anything that cannot be verified is reported as غير متحقق, never as done.

import (
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strconv"
)

const (
	scoreDone    = "مكتوبة كود كامل ومتوصلة"
	scorePartial = "موجودة بس ناقصة"
	scoreNone    = "مش متوصلة"
	scoreUnknown = "غير متحقق"
)

type scoreItem struct {
	Key    string `json:"key"`
	Title  string `json:"title"`
	Group  string `json:"group"`
	State  string `json:"state"`
	Reason string `json:"reason"`
}

// scoreFeature decides one feature's state.
//   - none of its paths registered            -> مش متوصلة
//   - some registered, some not               -> موجودة بس ناقصة
//   - all registered, probe answered 5xx/404  -> موجودة بس ناقصة
//   - all registered, probe answered 2xx      -> مكتوبة كود كامل ومتوصلة
//   - all registered, no probe or other code  -> غير متحقق (wiring proven, behaviour not)
//
// probe returns the HTTP status of a read-only GET, or 0 when it could not run.
func scoreFeature(c featureCard, group string, registered func(path string) bool, probe func(path string) int) scoreItem {
	it := scoreItem{Key: c.Key, Title: c.Title, Group: group}
	reg := 0
	for _, p := range c.Paths {
		if registered(p) {
			reg++
		}
	}
	switch {
	case len(c.Paths) == 0:
		it.State, it.Reason = scoreUnknown, "الميزة مالهاش endpoint معلن في الكتالوج"
	case reg == 0:
		it.State, it.Reason = scoreNone, "ولا endpoint من endpoints الميزة متسجل في الراوتر"
	case reg < len(c.Paths):
		it.State, it.Reason = scorePartial, "بعض الـendpoints متسجلة وبعضها لا"
	case c.Probe == "":
		// no declared probe: try the feature's own paths with a plain GET and take
		// the first one that answers 2xx. It really ran, so the state is verified.
		verified := false
		for _, p := range c.Paths {
			if code := probe(p); code >= 200 && code < 300 {
				it.State, it.Reason = scoreDone, "كل الـendpoints متسجلة واختبار قراءة على "+p+" رجع HTTP "+strconv.Itoa(code)
				verified = true
				break
			}
		}
		if !verified {
			it.State, it.Reason = scoreUnknown, "متوصلة في الراوتر بس مفيش اختبار قراءة آمن يثبت إنها بتشتغل"
		}
	default:
		code := probe(c.Probe)
		switch {
		case code == 0:
			it.State, it.Reason = scoreUnknown, "الاختبار ماقدرش يشتغل"
		case code >= 200 && code < 300:
			it.State, it.Reason = scoreDone, "كل الـendpoints متسجلة واختبار القراءة رجع HTTP "+strconv.Itoa(code)
		case code >= 500 || code == 404:
			it.State, it.Reason = scorePartial, "متسجلة بس اختبار القراءة رجع HTTP "+strconv.Itoa(code)
		default:
			it.State, it.Reason = scoreUnknown, "اختبار القراءة رجع HTTP "+strconv.Itoa(code)+" ومقدرتش أحكم"
		}
	}
	return it
}

// buildScorecard assembles the full report from real inputs.
func buildScorecard(gates int, routeList []string, registered func(path string) bool, groups []featureGroup, probe func(path string) int) map[string]any {
	routes := map[string]bool{}
	for _, r := range routeList {
		routes[r] = true
	}
	// z250: عدد الراوتس اللي الـmux اللي بيخدم فعلًا بيسجّلها، مش عدد اللي في القايمة
	// العامة. قبل كده كان بياخد len(routes) كأن كلها متوصلة، فأي mux صغير (تست، أو
	// نسخة ناقصة) كان بياخد عدد البرنامج الكامل.
	regCount := len(routes)
	if registered == nil {
		registered = func(p string) bool { return routes[p] }
	} else {
		regCount = 0
		for r := range routes {
			if registered(r) {
				regCount++
			}
		}
	}
	items := []scoreItem{}
	counts := map[string]int{scoreDone: 0, scorePartial: 0, scoreNone: 0, scoreUnknown: 0}
	for _, grp := range groups {
		for _, c := range grp.Cards {
			it := scoreFeature(c, grp.Name, registered, probe)
			counts[it.State]++
			items = append(items, it)
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Group < items[j].Group })
	// The real endpoint count when the source sits next to the binary, the honest
	// floor label when it does not.
	exe, _ := os.Executable()
	endpoints, endpointsTotal, endpointsNote, scan := endpointCount(exe, regCount)
	return map[string]any{
		"ok":    true,
		"gates": gates,
		// ServeMux cannot list its routes and some files register with mux.HandleFunc
		// directly (not through regAPI), so this is a floor, not the full total.
		"endpoints":       endpoints,
		"endpoints_note":  endpointsNote,
		"endpoints_total": endpointsTotal,
		"endpoints_scan":  scan,
		"features":        items,
		"counts":          counts,
		"total":           len(items),
		"note":            "الأرقام مقروءة من الكود الشغال (عدد البوابات، الـendpoints المتسجلة، اختبار قراءة لكل ميزة). أي حاجة ماقدرتش أتأكد منها مكتوبة غير متحقق.",
	}
}

// registerScorecard adds GET /api/scorecard. Merge line (next to registerFeaturesUI in extras.go):
//
//	g.registerScorecard(mux)
func (g *Gateway) registerScorecard(mux *http.ServeMux) {
	g.regAPI(mux, "/api/scorecard", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "GET only", http.StatusMethodNotAllowed)
			return
		}
		probe := func(path string) int {
			if path == "/api/scorecard" {
				return 0
			}
			req := httptest.NewRequest(http.MethodGet, path, nil)
			if listenAddr != "" {
				req.Host = listenAddr
			}
			rec := httptest.NewRecorder()
			func() {
				defer func() { recover() }()
				mux.ServeHTTP(rec, req)
			}()
			return rec.Code
		}
		// A path counts as registered only when the mux resolves it to its own exact
		// pattern (the catch-all "/" does not count). This sees routes registered
		// through regAPI and directly through mux.HandleFunc alike.
		registered := func(path string) bool {
			_, pat := mux.Handler(httptest.NewRequest(http.MethodGet, path, nil))
			return pat == path || pat == "GET "+path
		}
		jsonOut(w, buildScorecard(GateCount(), g.apiRoutes, registered, featureCatalog(), probe))
	})
}
