package app

// z240: سلسلة الراوتر تحت أوضاع فشل المزودين — بمزودين مزيّفين محليين.
//
// كل رد هنا من سيرفر محلي مزيّف، مفيش أي مزود حقيقي ومفيش أي مفتاح حقيقي
// (المفاتيح نص وهمي زي "sk-test-not-a-real-key"). النتايج دي «محاكاة»، مش فحص حقيقي.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// twoProviders: مزود أول بيرد بالسلوك اللي التست عايزه، ومزود تاني بيرد نجاح.
func twoProviders(t *testing.T, first http.HandlerFunc) (g *Gateway, firstHits, secondHits *int32) {
	t.Helper()
	a, b := new(int32), new(int32)
	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(a, 1)
		first(w, r)
	}))
	t.Cleanup(srvA.Close)
	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(b, 1)
		ok("m-strong")(w, r)
	}))
	t.Cleanup(srvB.Close)
	g = testGW(t)
	setup(g,
		[]Provider{
			{ID: "pfirst", Name: "first", BaseURL: srvA.URL, Enabled: true, LimitScope: "account"},
			{ID: "psecond", Name: "second", BaseURL: srvB.URL, Enabled: true, LimitScope: "account"},
		},
		[]Account{
			{ID: "a1", Provider: "pfirst", Enabled: true, Key: "sk-test-not-a-real-key"},
			{ID: "b1", Provider: "psecond", Enabled: true, Key: "sk-test-not-a-real-key"},
		},
		map[string][]string{"pfirst": {"m-strong"}, "psecond": {"m-strong"}},
	)
	return g, a, b
}

func TestRouterFallsBackOnProviderFailures(t *testing.T) {
	cases := []struct {
		name  string
		first http.HandlerFunc
	}{
		{"500 من المزود الأول", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(500)
			w.Write([]byte(`{"error":{"message":"internal"}}`))
		}},
		{"رد فاضي 200", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(200)
		}},
		{"رد مش JSON", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(200)
			w.Write([]byte("<html>gateway</html>"))
		}},
		{"429 من المزود", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(429)
			w.Write([]byte(`{"error":{"message":"rate limited"}}`))
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g, a, b := twoProviders(t, c.first)
			w := post(g, "m-strong", false)
			if w.Code != 200 {
				t.Fatalf("السلسلة مارجّعتش نجاح من المزود التاني: %d %s", w.Code, w.Body.String())
			}
			if atomic.LoadInt32(a) == 0 {
				t.Fatal("المزود الأول ماتجربش أصلًا")
			}
			if atomic.LoadInt32(b) == 0 {
				t.Fatal("المزود التاني ماتجربش بعد فشل الأول")
			}
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("رد السلسلة مش JSON: %s", w.Body.String())
			}
			if got := w.Header().Get("X-Gateway-Provider"); got != "psecond" {
				t.Fatalf("الرد اتحسب على مزود غلط: %q", got)
			}
			if from := w.Header().Get("X-Zaynox-Fallback-From"); from == "" {
				t.Fatal("الرد مابيقولش إنه جاي بعد فشل مزود تاني")
			}
		})
	}
}

func TestRouterStopsWithAReasonWhenEveryProviderFails(t *testing.T) {
	fail := func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		w.Write([]byte(`{"error":{"message":"down"}}`))
	}
	srvA := httptest.NewServer(http.HandlerFunc(fail))
	t.Cleanup(srvA.Close)
	g := testGW(t)
	setup(g,
		[]Provider{{ID: "pfirst", Name: "first", BaseURL: srvA.URL, Enabled: true, LimitScope: "account"}},
		[]Account{{ID: "a1", Provider: "pfirst", Enabled: true, Key: "sk-test-not-a-real-key"}},
		map[string][]string{"pfirst": {"m-strong"}},
	)
	w := post(g, "m-strong", false)
	if w.Code == 200 {
		t.Fatalf("كل المزودين فشلوا والرد نجح: %s", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "error") {
		t.Fatalf("الرد مش فيه خطأ مكتوب: %s", w.Body.String())
	}
	if strings.TrimSpace(w.Body.String()) == "" {
		t.Fatal("الرد فاضي — المستخدم مش هيعرف إيه حصل")
	}
}
