package app

// D27: error explanation library: common errors -> Egyptian-Arabic explanation and next step.

import (
	"net/http"
	"regexp"
)

type sdErrExp struct {
	ID      string `json:"id"`
	Explain string `json:"explain"`
	Action  string `json:"action"`
	re      *regexp.Regexp
}

var sdErrLib = []sdErrExp{
	{ID: "rate_limit", re: regexp.MustCompile(`(?i)\b429\b|rate.?limit|too many requests|quota exceeded`), Explain: "المزود وقّفك مؤقتا لأنك عديت حد الطلبات (rate limit).", Action: "استنى شوية، البوابة بتحوّل لموديل تاني لوحدها. ضيف حساب تاني لو بيتكرر."},
	{ID: "bad_key", re: regexp.MustCompile(`(?i)\b401\b|invalid api key|incorrect api key|unauthori[sz]ed|invalid.?token`), Explain: "المفتاح مرفوض (غلط أو منتهي).", Action: "اتأكد من المفتاح من موقع المزود وحطه تاني من غير مسافات."},
	{ID: "forbidden", re: regexp.MustCompile(`(?i)\b403\b|forbidden|permission denied|not allowed`), Explain: "المزود رافض الطلب ده لحسابك (صلاحيات أو منطقة).", Action: "راجع إعدادات الحساب أو جرب موديل تاني."},
	{ID: "not_found", re: regexp.MustCompile(`(?i)\b404\b|model.*not found|does not exist|no such model`), Explain: "الموديل أو العنوان مش موجود عند المزود.", Action: "حدّث قائمة الموديلات، ممكن الموديل اتشال."},
	{ID: "billing", re: regexp.MustCompile(`(?i)\b402\b|insufficient.?(funds|credit|balance)|billing|payment required`), Explain: "الموديل ده محتاج رصيد مدفوع.", Action: "التطبيق بيستبعده لوحده. استخدم موديل مجاني تاني."},
	{ID: "context", re: regexp.MustCompile(`(?i)context.?length|maximum context|too many tokens|token limit|prompt is too long`), Explain: "المحادثة أو الملف أطول من اللي الموديل يستحمله.", Action: "قصّر الرسالة أو استخدم تلخيص المحادثة (context compaction)."},
	{ID: "server", re: regexp.MustCompile(`(?i)\b50[0234]\b|internal server error|bad gateway|service unavailable|overloaded`), Explain: "مشكلة عند المزود نفسه، مش عندك.", Action: "حاول بعد دقيقة. البوابة بتجرب موديل تاني تلقائي."},
	{ID: "timeout", re: regexp.MustCompile(`(?i)timeout|timed out|deadline exceeded`), Explain: "الرد اتأخر أوي والطلب اتقطع.", Action: "جرب تاني أو اختار موديل أسرع."},
	{ID: "network", re: regexp.MustCompile(`(?i)no such host|connection refused|connection reset|dial tcp|network is unreachable|\bEOF\b`), Explain: "مفيش اتصال بالإنترنت أو المزود مش واصله.", Action: "اتأكد من النت والـ VPN أو الـ firewall."},
	{ID: "safety", re: regexp.MustCompile(`(?i)content.?policy|safety|blocked.*content|refus`), Explain: "الموديل رفض الطلب لأسباب سياسة المحتوى.", Action: "صيغ الطلب بشكل تاني أو جرب موديل تاني."},
}

func sdExplainErr(text string) (sdErrExp, bool) {
	for _, e := range sdErrLib {
		if e.re.MatchString(text) {
			return e, true
		}
	}
	return sdErrExp{}, false
}

func (g *Gateway) registerErrExplain(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/error-explain", func(w http.ResponseWriter, r *http.Request) {
		txt := r.URL.Query().Get("text")
		if txt == "" {
			var lib []sdErrExp
			lib = append(lib, sdErrLib...)
			jsonOut(w, map[string]any{"ok": true, "empty": true, "hint": "الصق نص الخطأ في text= وهشرحهولك.", "library": lib})
			return
		}
		if e, ok := sdExplainErr(redact(txt)); ok {
			jsonOut(w, map[string]any{"ok": true, "match": e})
			return
		}
		sdHint(w, "مش لاقي شرح جاهز للخطأ ده. انسخه كامل واسأل في الشات.", nil)
	})
}
