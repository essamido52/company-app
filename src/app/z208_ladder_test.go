package app

import (
	"strings"
	"testing"
)

// 208: السلم بيصعّد بالدور، ولما مفيش موديل أقوى لازم يقولها صريح بدل ما يكرر
// نفس الموديل من غير ما حد يعرف.
func TestZ208LadderSaysWhenNoStrongerModelExists(t *testing.T) {
	g := testGW(t)
	// موديل واحد بس متاح: كل النطاقات بترجع لنفس الموديل
	g.Models = map[string][]string{pollProviderID: {pollModel}}
	for i := range g.Providers {
		if g.Providers[i].ID == pollProviderID {
			g.Providers[i].Enabled = true
		}
	}
	e := &Engine{g: g}
	h1 := e.ladderHintAt(lvlBuilder)
	h2 := e.ladderHintAt(lvlMaestro)
	if !g.ladderSameModel(h1, h2) {
		t.Fatalf("موديل واحد متاح والبرنامج شايف إن الصعود بيغيّر الموديل: %q vs %q", h1, h2)
	}
	// نفس النطاق = نفس الموديل
	if !g.ladderSameModel(h1, h1) {
		t.Fatal("نفس النطاق اتقري كأنه موديل مختلف")
	}
	// نطاق مفيش فيه ولا مرشح بيتقري مختلف (مش بنقول نفس الموديل على العمياني)
	if g.ladderSameModel("auto-band:7:12", "auto-band:1:1") && len(g.bandCandidates("auto-band:1:1")) == 0 {
		t.Fatal("نطاق فاضي اتقري كأنه نفس الموديل")
	}
	// والنص اللي بيطلع للمستخدم بيقول الحقيقة
	if !strings.Contains(noStrongerModelText, "مفيش موديل أقوى متاح") || !strings.Contains(noStrongerModelText, "نفس الموديل") {
		t.Fatalf("نص الرسالة مش واضح: %q", noStrongerModelText)
	}
}
