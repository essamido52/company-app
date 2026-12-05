package app

// Item 202: the twelve engineering tools that were built as native equivalents
// of well-known tools (semgrep, gitleaks, ast-grep, osv-scanner, golangci-lint,
// keploy, CrewAI, promptfoo, LightRAG, Context7, LLMLingua, Langfuse). Each one
// already had a route; this file gives them one place the owner can see and run
// them from, with an honest state per tool: ready now, or waiting on an install
// or an opt-in, never a made-up "done".

import (
	"net/http"
)

type engTool struct {
	ID        string `json:"id"`
	Ar        string `json:"ar"`
	From      string `json:"from"`
	What      string `json:"what"`
	Route     string `json:"route"`
	Method    string `json:"method"`
	Needs     string `json:"needs"` // "" | "project" | "pattern" | "symbol" | "library" | "text"
	Hint      string `json:"hint"`
	Ready     bool   `json:"ready"`
	ReadyNote string `json:"ready_note"`
}

// engToolList is the catalog. The order is the order the owner reads them in:
// code checks first, then team/eval/graph/docs/compress/trace.
func (g *Gateway) engToolList() []engTool {
	has := func(name string) bool {
		if lookPathFn == nil {
			return false
		}
		_, err := lookPathFn(name)
		return err == nil
	}
	docsOn := g.fOptin("docslookup") || g.docsReadCache("react") != nil
	note := func(ok bool, yes, no string) string {
		if ok {
			return yes
		}
		return no
	}
	return []engTool{
		{ID: "patterns", Ar: "قواعد البحث في الكود", From: "semgrep", Route: "/api/patterns/scan", Method: "GET", Needs: "project",
			What:  "بيدور على أنماط خطرة في كود المشروع (تنفيذ أوامر، SQL مبنية بالسلاسل، أسرار مكتوبة).",
			Ready: true, ReadyNote: note(has("semgrep"), "semgrep متثبت، بيشتغل مع القواعد المدمجة.", "semgrep مش متثبت، القواعد المدمجة بتشتغل بدالها.")},
		{ID: "secretscan", Ar: "فحص الأسرار", From: "gitleaks", Route: "/api/secretscan", Method: "GET", Needs: "project",
			What:  "بيدور على مفاتيح وتوكيلات مكتوبة في الملفات ويعرض مكانها من غير ما يطبع المفتاح كامل.",
			Ready: true, ReadyNote: "مدمج، مفيش تثبيت."},
		{ID: "structural", Ar: "بحث بالشكل", From: "ast-grep", Route: "/api/structural", Method: "GET", Needs: "pattern",
			Hint: "مثال: fmt.Println($$$ARGS)", What: "بيدور على كود بالشكل مش بالنص، وبيقدر يستبدل ويوري الفرق قبل التطبيق.",
			Ready: true, ReadyNote: note(has("ast-grep"), "ast-grep متثبت.", "ast-grep مش متثبت، المطابق المدمج بيشتغل بداله.")},
		{ID: "depsaudit", Ar: "فحص الحزم", From: "osv-scanner", Route: "/api/depsaudit", Method: "GET", Needs: "project",
			What:  "بيقرا go.mod وpackage.json وبيشوف الثغرات المعروفة، والاتصال بالنت اختياري ومقفول.",
			Ready: true, ReadyNote: note(has("osv-scanner"), "osv-scanner متثبت.", "osv-scanner مش متثبت، الفحص المحلي بيشتغل.")},
		{ID: "lintgate", Ar: "بوابة اللينت", From: "golangci-lint", Route: "/api/lintgate", Method: "GET", Needs: "project",
			What:  "بيمنع الكود الوحش من إنه يعدي: دوال فاضية، أخطاء متجاهلة، TODO معلقة.",
			Ready: true, ReadyNote: note(has("golangci-lint"), "golangci-lint متثبت.", "golangci-lint مش متثبت، الفحص المدمج بيشتغل.")},
		{ID: "replay", Ar: "تسجيل وإعادة التشغيل", From: "keploy", Route: "/api/replay/list", Method: "GET", Needs: "",
			What:  "بيسجل طلب وردّه ويعيد تشغيله بعدين بنفس النتيجة، بدل ما تكتب تست من الأول.",
			Ready: true, ReadyNote: "مدمج، مفيش تثبيت."},
		{ID: "teamroles", Ar: "فريق الأدوار", From: "CrewAI", Route: "/api/teamroles", Method: "GET", Needs: "project",
			What:  "أدوار في المشروع (مهندس، مراجع، كاتب تستات) ومهام مرتبة بترتيب الاعتماد بينها.",
			Ready: true, ReadyNote: "مدمج، مفيش تثبيت."},
		{ID: "evals", Ar: "اختبار البرومبت", From: "promptfoo", Route: "/api/evals", Method: "GET", Needs: "",
			What:  "بتحط حالات ونتيجة متوقعة، ويقيس كل نموذج ويقول مين عدّى ومين لأ.",
			Ready: true, ReadyNote: "مدمج، مفيش تثبيت."},
		{ID: "graph", Ar: "خريطة المشروع", From: "LightRAG", Route: "/api/graph", Method: "GET", Needs: "symbol",
			Hint: "مثال: buildProjectGraph", What: "بيربط الملفات والدوال والأنواع اللي بتستخدم بعض، وبيرجع الملفات المترابطة.",
			Ready: true, ReadyNote: "مدمج، مفيش تثبيت."},
		{ID: "docslookup", Ar: "توثيق المكتبات", From: "Context7", Route: "/api/docslookup", Method: "GET", Needs: "library",
			Hint: "مثال: react", What: "بيجيب توثيق مكتبة ويحفظه محلي، فالمرة اللي بعدها بتتخدم من الكاش حتى لو النت قاطع.",
			Ready: docsOn, ReadyNote: note(docsOn, "مفعّل، بيبعت اسم المكتبة بس.", "جلب التوثيق من النت مقفول (الوضع الطبيعي). بيفضل شغال من الكاش المحفوظ.")},
		{ID: "compress", Ar: "ضغط البرومبت", From: "LLMLingua", Route: "/api/promptcompress", Method: "POST", Needs: "text",
			Hint: "الصق البرومبت الطويل", What: "بيقصّر البرومبت الطويل من غير ما يلمس الكود ولا الأسطر اللي فيها أرقام.",
			Ready: true, ReadyNote: "مدمج، مفيش تثبيت."},
		{ID: "traces", Ar: "التتبع", From: "Langfuse", Route: "/api/traces/summary", Method: "GET", Needs: "",
			What:  "كل طلب بيتسجل بمراحله ووقته عشان تعرف الطلب اتأخر فين، وكله محلي.",
			Ready: true, ReadyNote: "مدمج، مفيش تثبيت."},
	}
}

func (g *Gateway) handleEngTools(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonOut(w, map[string]any{"error": "GET بس"})
		return
	}
	list := g.engToolList()
	ready := 0
	for _, t := range list {
		if t.Ready {
			ready++
		}
	}
	jsonOut(w, map[string]any{"tools": list, "count": len(list), "ready": ready})
}
