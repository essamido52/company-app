package app

import "testing"

// z125: من غير أي مفتاح، الشات العادي بيشتغل على المزود المجاني بدون مفتاح،
// والبناء والعمل القوي بيفضلوا مرفوضين (مفيش تشغيل على موديل أضعف).
func TestZ125KeylessChatUsesFreeModel(t *testing.T) {
	g, _ := engGW(t, buildLLM(nil))
	g.Providers = []Provider{pollinationsDefault()}
	if g.hasAnyKey() {
		t.Fatal("مفيش مفاتيح المفروض")
	}
	chat := g.candidates("auto")
	if len(chat) == 0 {
		t.Fatal("الشات العادي فاضي من غير مفتاح")
	}
	if !isPollinationsProvider(chat[0].Prov) {
		t.Fatalf("الشات مش رايح على المزود المجاني: %+v", chat[0].Prov)
	}
	// z126: من غير مفتاح، البناء كمان بيمشي على الموديل المجاني بقرار المالك.
}
