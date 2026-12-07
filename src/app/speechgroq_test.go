package app

// الصوت بالعربي: المسار الأساسي Groq whisper-large-v3 بمفتاح المستخدم، والطلب لازم
// يطلع بـlanguage=ar، والنص يرجع للواجهة. ومن غير مفتاح، المسار بيرجع لمحرك ويندوز
// بدل ما الزرار يبقى ميت.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// wavStub بيبني WAV صغير صالح للاختبار (44 بايت هيدر + بيانات فاضية).
func wavStub() []byte {
	b := make([]byte, 44+3200)
	copy(b, "RIFF")
	copy(b[8:], "WAVE")
	return b
}

func TestSpeechGoesToGroqInArabic(t *testing.T) {
	var gotLang, gotModel, gotAuth, gotCT string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotCT = r.Header.Get("Content-Type")
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			t.Errorf("الطلب مش multipart: %v", err)
		}
		gotLang = r.FormValue("language")
		gotModel = r.FormValue("model")
		if f, _, err := r.FormFile("file"); err == nil {
			io.Copy(io.Discard, f)
			f.Close()
		} else {
			t.Errorf("مفيش ملف صوت في الطلب: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"text":"عايز أضيف ميزة البحث"}`))
	}))
	defer srv.Close()
	oldURL := groqSTTURL
	groqSTTURL = srv.URL
	defer func() { groqSTTURL = oldURL }()

	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g.Accounts = []Account{{ID: "g1", Provider: "groq", Key: "sk-test", Enabled: true}}

	w := call(g, "/api/speech/transcribe", nil)
	_ = w
	req := localReq("POST", "http://127.0.0.1/api/speech/transcribe", strings.NewReader(string(wavStub())))
	req.Header.Set("X-Owner-Token", g.ownerToken)
	req.Header.Set("Content-Type", "audio/wav")
	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, req)

	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("الرد مش JSON: %v (%s)", err, rec.Body.String())
	}
	if out["text"] != "عايز أضيف ميزة البحث" {
		t.Fatalf("النص العربي مارجعش: %v", out)
	}
	if out["engine"] != "groq" {
		t.Fatalf("لازم يقول إن المحرك Groq: %v", out)
	}
	if gotLang != "ar" {
		t.Fatalf("لازم language=ar، وصل %q", gotLang)
	}
	if gotModel != "whisper-large-v3" {
		t.Fatalf("الموديل غلط: %q", gotModel)
	}
	if !strings.Contains(gotAuth, "sk-test") {
		t.Fatalf("المفتاح ماتبعتش: %q", gotAuth)
	}
	if !strings.HasPrefix(gotCT, "multipart/form-data") {
		t.Fatalf("نوع الطلب غلط: %q", gotCT)
	}
}

// من غير مفتاح Groq: مفيش طلب لـGroq، وبيرجع لمحرك ويندوز (اللي بيقول الحقيقة على
// الجهاز ده) بدل ما يرمي خطأ تقني.
func TestSpeechWithoutGroqKeyFallsBack(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.Write([]byte(`{"text":"x"}`))
	}))
	defer srv.Close()
	oldURL := groqSTTURL
	groqSTTURL = srv.URL
	defer func() { groqSTTURL = oldURL }()

	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g.Accounts = nil
	req := localReq("POST", "http://127.0.0.1/api/speech/transcribe", strings.NewReader(string(wavStub())))
	req.Header.Set("X-Owner-Token", g.ownerToken)
	req.Header.Set("Content-Type", "audio/wav")
	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, req)

	if called {
		t.Fatal("من غير مفتاح مفيش داعي يبعت لـGroq")
	}
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	if out["engine"] == "groq" {
		t.Fatalf("قال إنه Groq من غير مفتاح: %v", out)
	}
}
