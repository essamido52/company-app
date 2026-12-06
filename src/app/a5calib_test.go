package app

// 5: the protocol calibration makes a real, small, user-triggered call per provider with the key
// that is already stored, and the key never appears in the answer or in the saved result.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func calibServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
}

func TestCalibrationCallsTheProviderAndReportsRealNumbers(t *testing.T) {
	srv := calibServer(t, 200, `{"model":"m-small","choices":[{"message":{"role":"assistant","content":"OK"}}]}`)
	defer srv.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "p", BaseURL: srv.URL, Enabled: true, LimitScope: "account"}},
		[]Account{{ID: "a1", Provider: "p", Label: "حسابي", Key: "sk-REAL-KEY-abcdef", Enabled: true}},
		map[string][]string{"p": {"big-model", "m-small"}})
	res := g.runProtocolCalibration(context.Background())
	if res.Calls != 1 {
		t.Fatalf("طلب واحد بس: %+v", res)
	}
	if len(res.Rows) == 0 || !res.Rows[0].OK {
		t.Fatalf("لازم ينجح: %+v", res.Rows)
	}
	if res.Rows[0].Model != "m-small" {
		t.Fatalf("لازم يختار الأرخص من القايمة: %+v", res.Rows[0])
	}
	if res.Rows[0].Reply == "" || res.Saved == "" {
		t.Fatalf("لازم يقول الرد ويحفظ النتيجة: %+v", res)
	}
}

func TestCalibrationNamesAKnownErrorAndNeverLeaksTheKey(t *testing.T) {
	const key = "sk-LEAK-9f8e7d6c5b4a"
	srv := calibServer(t, 401, `{"error":{"message":"Unauthorized: invalid api key `+key+`","type":"auth"}}`)
	defer srv.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "p", BaseURL: srv.URL, Enabled: true}},
		[]Account{{ID: "a1", Provider: "p", Key: key, Enabled: true}},
		map[string][]string{"p": {"m-small"}})
	res := g.runProtocolCalibration(context.Background())
	if len(res.Rows) == 0 || res.Rows[0].OK {
		t.Fatalf("المفتاح مرفوض، لازم يفشل: %+v", res.Rows)
	}
	if res.Rows[0].ErrorKind == "" || res.Rows[0].ErrorKind == "خطأ من المزود" {
		t.Fatalf("لازم يقول نوع الخطأ المعروف: %+v", res.Rows[0])
	}
	b, _ := json.Marshal(res)
	if strings.Contains(string(b), key) {
		t.Fatalf("المفتاح طلع في الرد: %s", b)
	}
	file, err := os.ReadFile(res.Saved)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(file), key) {
		t.Fatalf("المفتاح اتكتب في ملف النتايج")
	}
}

func TestCalibrationSaysSoWhenThereIsNoStoredKey(t *testing.T) {
	g := testGW(t)
	res := g.runProtocolCalibration(context.Background())
	if res.Calls != 0 {
		t.Fatalf("مفيش مفتاح يعني مفيش طلبات: %+v", res)
	}
	if res.HasAnyKey {
		t.Fatal("مفيش مفتاح مخزّن")
	}
	if !strings.Contains(res.Note, "مفيش") {
		t.Fatalf("لازم يقول بصراحة إن مفيش مفتاح: %s", res.Note)
	}
	for _, r := range res.Rows {
		if r.ErrorKind != "مفيش مفتاح مخزّن" {
			t.Fatalf("كل سطر بروتوكول لازم يقولها: %+v", r)
		}
	}
}

func TestCalibrationGivesEveryProtocolALine(t *testing.T) {
	g := testGW(t)
	res := g.runProtocolCalibration(context.Background())
	got := map[string]bool{}
	for _, r := range res.Rows {
		got[r.Protocol] = true
	}
	for _, p := range []string{"OpenAI-compatible", "Anthropic", "Ollama"} {
		if !got[p] {
			t.Fatalf("البروتوكول %s مالوش سطر: %+v", p, res.Rows)
		}
	}
}

func TestCalibrationProtocolComesFromTheAddress(t *testing.T) {
	cases := map[string]string{
		"https://api.anthropic.com/v1": "Anthropic",
		"http://127.0.0.1:11434/v1":    "Ollama",
		"https://api.openai.com/v1":    "OpenAI-compatible",
		"https://openrouter.ai/api/v1": "OpenAI-compatible",
	}
	for base, want := range cases {
		if got := calibProtocol(Provider{BaseURL: base}); got != want {
			t.Errorf("%s: عايز %s، طلع %s", base, want, got)
		}
	}
}

func TestTheCalibrationRoutesRunAndReadBack(t *testing.T) {
	srv := calibServer(t, 200, `{"choices":[{"message":{"content":"OK"}}]}`)
	defer srv.Close()
	g := testGW(t)
	setup(g, []Provider{{ID: "p", BaseURL: srv.URL, Enabled: true}},
		[]Account{{ID: "a1", Provider: "p", Key: "sk-K-123456789", Enabled: true}},
		map[string][]string{"p": {"m-small"}})
	w := call(g, "/api/protocols/calibrate", map[string]string{})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"calls":1`) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "sk-K-123456789") {
		t.Fatal("المفتاح في الرد")
	}
	w2 := call(g, "/api/protocols/calibration", map[string]string{})
	if w2.Code != 200 || !strings.Contains(w2.Body.String(), `"rows"`) {
		t.Fatalf("لازم يقرا آخر نتيجة: %d %s", w2.Code, w2.Body.String())
	}
}
