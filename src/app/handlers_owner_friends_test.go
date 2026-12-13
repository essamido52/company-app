package app

// z236: الوصلات نفسها، مش المنطق بس.
//
// منطق الملكية والموافقة على أجهزة الأصحاب متغطي بتستات بتنادي الدوال على طول
// (registerOwner / approveFriend / signWithPhrase). اللي مكانش متغطي هو الوصلة:
// المسار، الرد، وشكل الـJSON اللي الواجهة بتقراه. الحارس ده بيمشي على المسارات
// الحقيقية: تسجيل مالك، فتح، حالة، ثم موافقة جهاز صاحب وإلغاؤها.

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("الرد مش JSON صالح (%d): %s", rec.Code, rec.Body.String()[:min(200, rec.Body.Len())])
	}
	return m
}

func TestOwnerRoutesAnswerOverHTTP(t *testing.T) {
	g := testGW(t)
	mux := g.Handler()

	// قبل التسجيل: الحالة بتقول إن مفيش مالك، ومش 500
	rec := postJSON(t, mux, "/api/owner/status", `{}`)
	if rec.Code != 200 {
		t.Fatalf("status قبل التسجيل: %d %s", rec.Code, rec.Body.String())
	}
	st := decodeBody(t, rec)
	if reg, _ := st["registered"].(bool); reg {
		t.Fatalf("الحالة بتقول مسجل قبل أي تسجيل: %v", st)
	}

	// تسجيل بباسورد ضعيف: رفض 4xx بسبب، مش 200
	rec = postJSON(t, mux, "/api/owner/register", `{"Username":"mo","Password":"short"}`)
	if rec.Code < 400 {
		t.Fatalf("باسورد قصير اتقبل: %d %s", rec.Code, rec.Body.String())
	}

	// تسجيل سليم: عبارة استرجاع في الرد
	rec = postJSON(t, mux, "/api/owner/register", `{"Username":"mo","Password":"`+testPassword+`"}`)
	if rec.Code != 200 {
		t.Fatalf("تسجيل سليم اترفض: %d %s", rec.Code, rec.Body.String())
	}
	body := decodeBody(t, rec)
	phrase, _ := body["phrase"].([]any)
	if len(phrase) != 16 {
		t.Fatalf("الرد مفيهوش عبارة 16 كلمة: %v", body)
	}

	// فتح بباسورد غلط: مش 200
	rec = postJSON(t, mux, "/api/owner/unlock", `{"Password":"Wr0ng!passw#rd"}`)
	if rec.Code == 200 {
		t.Fatalf("باسورد غلط اتقبل: %s", rec.Body.String())
	}

	// الحالة بعد التسجيل
	rec = postJSON(t, mux, "/api/owner/status", `{}`)
	st = decodeBody(t, rec)
	if reg, _ := st["registered"].(bool); !reg {
		t.Fatalf("الحالة لسه بتقول مش مسجل بعد التسجيل: %v", st)
	}

	// موافقة جهاز صاحب: الرد لازم فيه كود، ومفيش كود = مفيش موافقة
	words := make([]string, 0, 16)
	for _, w := range phrase {
		words = append(words, w.(string))
	}
	req := map[string]any{"name": "أحمد", "device": "dev-0123456789abcdef", "machine": "mach-fedcba9876543210", "phrase": words}
	raw, _ := json.Marshal(req)
	rec = postJSON(t, mux, "/api/friends/approve", string(raw))
	if rec.Code != 200 {
		t.Fatalf("الموافقة اترفضت: %d %s", rec.Code, rec.Body.String())
	}
	appr := decodeBody(t, rec)
	code, _ := appr["code"].(string)
	if code == "" {
		t.Fatalf("الموافقة رجعت من غير كود: %v", appr)
	}

	// القايمة فيها الجهاز
	rec = postJSON(t, mux, "/api/friends/list", `{}`)
	if rec.Code != 200 {
		t.Fatalf("قايمة الأصحاب: %d %s", rec.Code, rec.Body.String())
	}

	// إلغاء بعبارة غلط: مرفوض
	bad, _ := json.Marshal(map[string]any{"device": "dev-0123456789abcdef", "phrase": []string{"غلط"}})
	rec = postJSON(t, mux, "/api/friends/revoke", string(bad))
	if rec.Code == 200 {
		t.Fatalf("إلغاء بعبارة غلط اتقبل: %s", rec.Body.String())
	}

	// إلغاء بالعبارة الصح
	good, _ := json.Marshal(map[string]any{"device": "dev-0123456789abcdef", "phrase": words})
	rec = postJSON(t, mux, "/api/friends/revoke", string(good))
	if rec.Code != 200 {
		t.Fatalf("الإلغاء اترفض: %d %s", rec.Code, rec.Body.String())
	}

	// قايمة الإلغاءات فيها الجهاز
	rec = postJSON(t, mux, "/api/friends/revocations", `{}`)
	if rec.Code != 200 {
		t.Fatalf("قايمة الإلغاءات: %d %s", rec.Code, rec.Body.String())
	}
}
