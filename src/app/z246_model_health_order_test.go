package app

// z246: صحة الموديلات بتغيّر الترتيب: موديل بيرجع 500/429 بشكل متكرر بيتأخر لآخر
// السلسلة، وأول ما ينجح بيرجع مكانه. بيتأخر مش بيتشال — عشان السلسلة ماتخلصش بسببه.
//
// كل الردود هنا من سيرفرات محلية مزيّفة: محاكاة، مش فحص حقيقي لمزود.

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestRepeatedFailureMovesAModelToTheEndAndRecoveryRestoresIt(t *testing.T) {
	var aHits, bHits int32
	var aFails int32 = 2 // أول ندوتين بيفشلوا، وبعدها بينجح
	aSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&aHits, 1)
		if n <= atomic.LoadInt32(&aFails) {
			w.WriteHeader(500)
			w.Write([]byte(`{"error":{"message":"down"}}`))
			return
		}
		ok("gpt-4o")(w, r)
	}))
	t.Cleanup(aSrv.Close)
	bSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&bHits, 1)
		ok("gpt-4o")(w, r)
	}))
	t.Cleanup(bSrv.Close)

	g := testGW(t)
	setup(g,
		[]Provider{
			{ID: "pa", Name: "a", BaseURL: aSrv.URL, Enabled: true, LimitScope: "account", CooldownSec: 1},
			{ID: "pb", Name: "b", BaseURL: bSrv.URL, Enabled: true, LimitScope: "account"},
		},
		[]Account{
			{ID: "a1", Provider: "pa", Enabled: true, Key: "sk-test-not-a-real-key"},
			{ID: "b1", Provider: "pb", Enabled: true, Key: "sk-test-not-a-real-key"},
		},
		map[string][]string{"pa": {"gpt-4o"}, "pb": {"gpt-4o"}},
	)
	st := g.getSettings()
	st.FreeOnly = false
	g.mu.Lock()
	g.settings = st
	g.mu.Unlock()

	// فشلين متتاليين لموديل pa (زي ما بيحصل على مدى وقت: التبريد بيمنع تكرار
	// سريع، والعدّاد بيتراكم من الأخطاء الحقيقية)
	g.mhNoteFail("pa", "gpt-4o", "المزود رد 500")
	g.mhNoteFail("pa", "gpt-4o", "المزود رد 500")
	if !g.mhDemoted("pa", "gpt-4o") {
		t.Fatal("الموديل اللي فشل مرتين ماتأخرش")
	}

	// النداء الجاي: pa متأخر، فـpb بيتجرب الأول
	beforeB := atomic.LoadInt32(&bHits)
	if w := post(g, "auto", false); w.Code != 200 {
		t.Fatalf("النداء بعد التأخير فشل: %d", w.Code)
	}
	if atomic.LoadInt32(&bHits) != beforeB+1 {
		t.Fatal("المزود السليم ماتجربش الأول بعد ما التاني اتأخر")
	}

	// pa رجع يشتغل: نجاح بيرجّعه مكانه
	g.mhNoteOK("pa", "gpt-4o")
	if g.mhDemoted("pa", "gpt-4o") {
		t.Fatal("الموديل فضل متأخر بعد ما نجح")
	}
	beforeA := atomic.LoadInt32(&aHits)
	if w := post(g, "auto", false); w.Code != 200 {
		t.Fatalf("النداء بعد الرجوع فشل: %d", w.Code)
	}
	if atomic.LoadInt32(&aHits) != beforeA+1 {
		t.Fatal("الموديل مارجعش مكانه بعد النجاح")
	}
}

func TestHealthOrderNeverDropsAModelFromTheChain(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		ok("gpt-4o")(w, r)
	}))
	t.Cleanup(srv.Close)
	g := testGW(t)
	setup(g,
		[]Provider{{ID: "pa", Name: "a", BaseURL: srv.URL, Enabled: true, LimitScope: "account"}},
		[]Account{{ID: "a1", Provider: "pa", Enabled: true, Key: "sk-test-not-a-real-key"}},
		map[string][]string{"pa": {"gpt-4o"}},
	)
	st := g.getSettings()
	st.FreeOnly = false
	g.mu.Lock()
	g.settings = st
	g.mu.Unlock()
	// موديل متأخر بس هو الوحيد المتاح: لازم يتجرب، مش يتشال
	g.mhNoteFail("pa", "gpt-4o", "500")
	g.mhNoteFail("pa", "gpt-4o", "500")
	if w := post(g, "auto", false); w.Code != 200 {
		t.Fatalf("الموديل الوحيد المتأخر اتشال من السلسلة: %d %s", w.Code, w.Body.String())
	}
	if atomic.LoadInt32(&hits) == 0 {
		t.Fatal("الموديل ماتجربش")
	}
}
