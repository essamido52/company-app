package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 156: أربع أشكال فشل مختلفة، وكل واحد لازم يطلع بنصه وخطوته الصح — مش كلهم
// «الـlimit خلص». الشكل الغلط بيودّي المستخدم يستنى ثانيتين ويبعت تاني بنفس
// المفتاح المرفوض، أو يدوّر على السجل والمشكلة معروفة.

type errBody struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

func errShape(t *testing.T, h http.HandlerFunc) (int, errBody) {
	t.Helper()
	up := httptest.NewServer(h)
	t.Cleanup(up.Close)
	g := testGW(t)
	setup(g,
		[]Provider{{ID: "custom", Name: "custom", BaseURL: "{base_url}", Enabled: true, LimitScope: "model"}},
		[]Account{{ID: "a1", Provider: "custom", Label: "k1", Key: "K", Enabled: true, Extra: map[string]string{"base_url": up.URL + "/v1"}}},
		map[string][]string{"custom": {"alpha"}},
	)
	g.Tiers = []TierRule{{Match: "alpha", Tier: 2}}
	w := post(g, "alpha", false)
	var body errBody
	json.Unmarshal(w.Body.Bytes(), &body)
	return w.Code, body
}

// 1) limit خلص: النص بيقول limit، ومش بيقول مفتاح مرفوض.
func TestErrShapeLimitIsNotAKeyProblem(t *testing.T) {
	code, b := errShape(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(429)
	})
	if code != 503 || b.Error.Type != "all_limits_exhausted" {
		t.Fatalf("limit must stay a limit: %d %q", code, b.Error.Type)
	}
	if !strings.Contains(b.Error.Message, "limit") {
		t.Fatalf("the limit message must say limit: %q", b.Error.Message)
	}
	if strings.Contains(b.Error.Message, "المفتاح مرفوض") {
		t.Fatalf("a limit is not a rejected key: %q", b.Error.Message)
	}
}

// 2) مزود مش موصول: النص بيقول الاتصال فشل، مش limit.
func TestErrShapeUnreachableProvider(t *testing.T) {
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := dead.URL
	dead.Close() // the port is closed now: the connection fails
	g := testGW(t)
	setup(g,
		[]Provider{{ID: "custom", Name: "custom", BaseURL: "{base_url}", Enabled: true, LimitScope: "model"}},
		[]Account{{ID: "a1", Provider: "custom", Label: "k1", Key: "K", Enabled: true, Extra: map[string]string{"base_url": deadURL + "/v1"}}},
		map[string][]string{"custom": {"alpha"}},
	)
	g.Tiers = []TierRule{{Match: "alpha", Tier: 2}}
	w := post(g, "alpha", false)
	var b errBody
	json.Unmarshal(w.Body.Bytes(), &b)
	if w.Code != 503 || b.Error.Type != "all_attempts_failed" {
		t.Fatalf("an unreachable provider is a failed attempt: %d %q", w.Code, b.Error.Type)
	}
	if !strings.Contains(b.Error.Message, "اتصالنا بالمزود فشل") {
		t.Fatalf("the message must name the broken connection: %q", b.Error.Message)
	}
	if strings.Contains(b.Error.Message, "limit") {
		t.Fatalf("an unreachable provider is not a limit: %q", b.Error.Message)
	}
}

// 3) مزود مردش في الوقت: سبب وخطوة خاصين، مش «المزود رجّع خطأ».
func TestErrShapeProviderTimeout(t *testing.T) {
	code, b := errShape(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(408)
	})
	if code != 503 || b.Error.Type != "all_attempts_failed" {
		t.Fatalf("a timeout is a failed attempt: %d %q", code, b.Error.Type)
	}
	if !strings.Contains(b.Error.Message, "مردش في الوقت") {
		t.Fatalf("the message must say the provider did not answer in time: %q", b.Error.Message)
	}
	if !strings.Contains(b.Error.Message, "الخطوة الجاية") {
		t.Fatalf("the message must carry its own next step: %q", b.Error.Message)
	}
}

// 4) مفيش حساب أصلاً: نص «مفيش حساب»، مش «limit خلص».
func TestErrShapeNoAccountAtAll(t *testing.T) {
	g := testGW(t)
	setup(g, nil, nil, nil)
	w := post(g, "alpha", false)
	var b errBody
	json.Unmarshal(w.Body.Bytes(), &b)
	if w.Code != 503 {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
	if b.Error.Type == "all_limits_exhausted" {
		t.Fatalf("no account at all is not a limit: %q", b.Error.Type)
	}
	if !strings.Contains(b.Error.Message, "مفيش حساب") {
		t.Fatalf("the message must say there is no account: %q", b.Error.Message)
	}
	if strings.Contains(b.Error.Message, "limit") {
		t.Fatalf("nothing was even tried, so it cannot be a limit: %q", b.Error.Message)
	}
}

// 5) المفتاح المرفوض في الشات العادي بيطلع بنصه النضيف، من غير JSON خام.
func TestChatSendRejectedKeyHasNoRawJSON(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		w.Write([]byte(`{"error":{"message":"invalid api key","type":"auth"}}`))
	}))
	t.Cleanup(up.Close)
	g := testGW(t)
	setup(g,
		[]Provider{{ID: "custom", Name: "custom", BaseURL: "{base_url}", Enabled: true, LimitScope: "model"}},
		[]Account{{ID: "a1", Provider: "custom", Label: "k1", Key: "bad", Enabled: true, Extra: map[string]string{"base_url": up.URL + "/v1"}}},
		map[string][]string{"custom": {"alpha"}},
	)
	g.Tiers = []TierRule{{Match: "alpha", Tier: 2}}
	req := localReq("POST", "http://127.0.0.1/api/chat/send", strings.NewReader(`{"Project":"p1","Text":"مرحبا"}`))
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, req)
	if w.Code != 503 {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
	var b errBody
	json.Unmarshal(w.Body.Bytes(), &b)
	if strings.Contains(b.Error.Message, "{") || strings.Contains(b.Error.Message, "attempts") {
		t.Fatalf("raw JSON must never reach the user: %q", b.Error.Message)
	}
	if !strings.Contains(b.Error.Message, "المفتاح مرفوض") {
		t.Fatalf("the message must name the rejected key: %q", b.Error.Message)
	}
}

// 6) الستريم: جسم رد الخطأ ما يوصلش للمستخدم كأنه نص الرد. الحل عند المصدر:
// الـtap بيمسك أي رد مش 200 بدل ما يبعته، والنص النضيف هو اللي بيتحوّل لحدث خطأ.
func TestStreamTapHoldsErrorBodiesAndKeepsTokens(t *testing.T) {
	// رد خطأ: بيتحجز، والسجل ما بيكتبش فيه حاجة
	rec := httptest.NewRecorder()
	tap := &streamTap{ResponseWriter: rec}
	tap.WriteHeader(503)
	tap.Write([]byte(`{"error":{"message":"المفتاح مرفوض (401/403). الخطوة الجاية: افتح صفحة الموديلات.","type":"all_attempts_failed","attempts":[{"provider":"custom"}]}}`))
	if rec.Body.Len() != 0 {
		t.Fatalf("the error body must not reach the stream, got %q", rec.Body.String())
	}
	msg := proxyErrMessage(tap.buf.Bytes())
	if !strings.Contains(msg, "المفتاح مرفوض") {
		t.Fatalf("the clean message must be read from the body, got %q", msg)
	}
	if strings.Contains(msg, "attempts") || strings.Contains(msg, "{") {
		t.Fatalf("the clean message still carries raw JSON: %q", msg)
	}
	// رد عادي: الأجزاء بتعدّي زي ما هي
	rec2 := httptest.NewRecorder()
	tap2 := &streamTap{ResponseWriter: rec2}
	tap2.WriteHeader(200)
	tap2.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"أهلا\"}}]}\n\n"))
	if rec2.Body.Len() == 0 || !strings.Contains(rec2.Body.String(), "أهلا") {
		t.Fatalf("tokens must pass through untouched, got %q", rec2.Body.String())
	}
}
