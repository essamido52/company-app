package app

// Item 218, part two: the marketing module's scope, written where the owner can
// see it. It says what the module really does today, what needs his own accounts
// or approval, and what stays out of the program on purpose. It is built from
// the same channel table the publisher uses, so it cannot drift from it.

import (
	"net/http"
	"strings"
)

type mktScopeItem struct {
	Ar    string `json:"ar"`
	State string `json:"state"`
}

type mktScopeOut struct {
	In       []mktScopeItem `json:"in"`
	NeedsYou []mktScopeItem `json:"needs_you"`
	Out      []mktScopeItem `json:"out"`
	Note     string         `json:"note"`
}

func (g *Gateway) mktScope() mktScopeOut {
	var chans []string
	for _, s := range mcSpecs {
		chans = append(chans, s.Name)
	}
	return mktScopeOut{
		In: []mktScopeItem{
			{Ar: "تحليلات محلية: زيارات وزوار مختلفين، تنزيلات، الصفحات اللي اتشافت واللي لأ، ونقطة توقف الزائر", State: "شغال من سيرفر المعاينة على جهازه"},
			{Ar: "فحص SEO لصفحات المشروع نفسه: العنوان والوصف والـH1 ونصوص الصور واللغة والموبايل", State: "شغال على ملفات HTML"},
			{Ar: "توليد محتوى عربي لكل قناة بحدودها الحقيقية", State: "شغال"},
			{Ar: "فيديو يوتيوب من سكربت: مشاهد وترجمة وعناوين وفصول ورندر mp4", State: "شغال، والرندر بـ ffmpeg لو متثبت"},
			{Ar: "النشر على " + strings.Join(chans, " و") + " بتوكنات صاحب الحساب", State: "شغال لما يحط توكنه"},
		},
		NeedsYou: []mktScopeItem{
			{Ar: "تحليلات المواقع الخارجية (Search Console وAnalytics)", State: "محتاجة حسابه، ومش بنلمس Google من جوه البرنامج"},
			{Ar: "الإعلانات المدفوعة وأي مصروف", State: "محتاجة موافقته لكل حملة"},
			{Ar: "قنوات زيادة غير الأربعة", State: "محتاجة موافقته وقواعد القناة"},
			{Ar: "رفع الفيديو على يوتيوب", State: "بإيده، أو بتوكن OAuth بتاعه"},
		},
		Out: []mktScopeItem{
			{Ar: "أي اتصال بـGoogle أو أي حساب من جوه البرنامج", State: "خارج النطاق"},
			{Ar: "سحب بيانات من مواقع تانية (scraping)", State: "خارج النطاق"},
			{Ar: "نشر تلقائي من غير توكن صاحب الحساب", State: "خارج النطاق"},
			{Ar: "تسجيل أي توكن في اللوج أو في أي ملف مقروء", State: "ممنوع"},
		},
		Note: "النطاق ده مبني من نفس جدول القنوات اللي النشر بيستخدمه، فلو قناة اتغيرت بيتغير معاها.",
	}
}

func (g *Gateway) handleMktScope(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, 405, "GET بس")
		return
	}
	jsonOut(w, g.mktScope())
}
