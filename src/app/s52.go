package app

// Items 52 and 84 (coverage map): the languages the program checks, written down in one place, and
// the outbound connections the program can make, in plain words. No proxy is built: the program is
// local and sends no usage data.

import "net/http"

var supportedLanguages = []string{"Go", "Python", "Node.js (JavaScript)"}

func (g *Gateway) privacyInfo() map[string]any {
	return map[string]any{
		"ok":             true,
		"languages":      supportedLanguages,
		"languages_note": "دي اللغات اللي الفحوصات (build وtest وتشغيل الكود) بتدعمها. أي لغة تانية ممكن تتكتب في المشروع، بس البرنامج مش هيفحصها.",
		"outbound": []map[string]string{
			{"to": "GitHub", "why": "فحص التحديث بس (مصدر التحديث بتاعك، وتقدر تغيّره من الإعدادات)"},
			{"to": "المزودين اللي انت ضفت مفتاحهم", "why": "طلبات الموديلات وقايمة الموديلات. المفتاح بيروح لمزوده بس"},
			{"to": "Pollinations (من غير مفتاح)", "why": "رد نصي خفيف للمهام الصغيرة بس، شغال افتراضيًا ومحدود بعدّاد يومي، وتقدر تقفله من الإعدادات"},
		},
		"never": []string{"مفيش telemetry ولا إرسال إحصاءات استخدام", "مفيش مفتاح بيتحط في الكود ولا بيتسجل في اللوج", "ملفات المشروع مبتطلعش من الجهاز غير ما انت تبعتها لموديل في طلب"},
	}
}

func (g *Gateway) registerPrivacyInfo(mux *http.ServeMux) {
	g.regAPI(mux, "/api/privacy-info", func(w http.ResponseWriter, r *http.Request) { jsonOut(w, g.privacyInfo()) })
}
