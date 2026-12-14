package app

// z240: «مجاني بس» بيتطبق وقت الاختيار نفسه، مش وقت جلب قايمة الموديلات بس.
// موديل مدفوع موجود في القايمة (اتضاف قبل ما المفتاح يتشغّل، أو من إضافة يدوية)
// مايتنفذش خالص لما «مجاني بس» شغال.

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestFreeOnlyBlocksPaidModelAtRequestTime(t *testing.T) {
	var paidHits, freeHits int32
	paidSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&paidHits, 1)
		ok("gpt-4o")(w, r)
	}))
	t.Cleanup(paidSrv.Close)
	freeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&freeHits, 1)
		ok("gpt-4o-free")(w, r)
	}))
	t.Cleanup(freeSrv.Close)

	g := testGW(t)
	setup(g,
		[]Provider{
			{ID: "ppaid", Name: "paid", BaseURL: paidSrv.URL, Enabled: true, LimitScope: "account"},
			{ID: "pfree", Name: "free", BaseURL: freeSrv.URL, Enabled: true, LimitScope: "account"},
		},
		[]Account{
			{ID: "a1", Provider: "ppaid", Enabled: true, Key: "sk-test-not-a-real-key"},
			{ID: "a2", Provider: "pfree", Enabled: true, Key: "sk-test-not-a-real-key"},
		},
		// الموديل المدفوع مكتوب الأول، فمن غير الحارس كان هياخد الدور
		map[string][]string{"ppaid": {"gpt-4o"}, "pfree": {"gpt-4o-free"}},
	)
	// «مجاني بس» شغال (وهو الافتراضي دلوقتي)، والموديل المدفوع معروف سعره
	g.mu.Lock()
	if g.modelPaid == nil {
		g.modelPaid = map[string]bool{}
	}
	g.modelPaid["ppaid/gpt-4o"] = true
	st := g.settings
	st.FreeOnly = true
	g.settings = st
	g.mu.Unlock()

	w := post(g, "auto", false)
	if w.Code != 200 {
		t.Fatalf("الطلب فشل مع إن فيه موديل مجاني: %d %s", w.Code, w.Body.String())
	}
	if atomic.LoadInt32(&paidHits) != 0 {
		t.Fatal("موديل مدفوع اتنفذ و«مجاني بس» شغال")
	}
	if atomic.LoadInt32(&freeHits) == 0 {
		t.Fatal("الموديل المجاني ماتجربش")
	}
	if got := w.Header().Get("X-Gateway-Provider"); got != "pfree" {
		t.Fatalf("الرد جاي من مزود غلط: %q", got)
	}
}

func TestFreeOnlyOffStillUsesTheStrongModel(t *testing.T) {
	var paidHits int32
	paidSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&paidHits, 1)
		ok("gpt-4o")(w, r)
	}))
	t.Cleanup(paidSrv.Close)
	g := testGW(t)
	setup(g,
		[]Provider{{ID: "ppaid", Name: "paid", BaseURL: paidSrv.URL, Enabled: true, LimitScope: "account"}},
		[]Account{{ID: "a1", Provider: "ppaid", Enabled: true, Key: "sk-test-not-a-real-key"}},
		map[string][]string{"ppaid": {"gpt-4o"}},
	)
	if g.freeOnlyOn() {
		// z241: الافتراضي بقى مفتوح — التست ده بيفتح المدفوع بإيده
		g.mu.Lock()
		st := g.settings
		st.FreeOnly = false
		g.settings = st
		g.mu.Unlock()
	}
	if w := post(g, "auto", false); w.Code != 200 {
		t.Fatalf("الطلب فشل و«مجاني بس» مقفول: %d %s", w.Code, w.Body.String())
	}
	if atomic.LoadInt32(&paidHits) == 0 {
		t.Fatal("الموديل ماتجربش و«مجاني بس» مقفول")
	}
}

// z241: الأصل مجاني. البرنامج الجديد بيبدأ و«مجاني بس» مفتوح، واللي عايز
// المدفوع بيفتحه بإيده من الشاشة.
func TestFreeOnlyIsOnByDefault(t *testing.T) {
	g := testGW(t)
	if !g.freeOnlyOn() {
		t.Fatal("البرنامج بيبدأ والمدفوع مسموح — الأصل إنه مايصرفش")
	}
	// موديل سعره مش معروف مايتقفلش: مزودين كتير طبقاتهم المجانية أسماءها عادية
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		ok("llama-3.3-70b")(w, r)
	}))
	t.Cleanup(srv.Close)
	setup(g,
		[]Provider{{ID: "pgroq", Name: "groq-like", BaseURL: srv.URL, Enabled: true, LimitScope: "account"}},
		[]Account{{ID: "a1", Provider: "pgroq", Enabled: true, Key: "sk-test-not-a-real-key"}},
		map[string][]string{"pgroq": {"llama-3.3-70b"}},
	)
	if w := post(g, "auto", false); w.Code != 200 {
		t.Fatalf("موديل سعره مش معروف اتقفل و«مجاني بس» شغال: %d %s", w.Code, w.Body.String())
	}
	if atomic.LoadInt32(&hits) == 0 {
		t.Fatal("الموديل ماتجربش")
	}
}
