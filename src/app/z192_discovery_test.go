package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// z192: الكتالوج العام بيتقرا: المجاني بالتكلفة صفر أو بالاسم، والمدفوع مابيدخلش.
func TestZ192CatalogParsesFreeModelsOnly(t *testing.T) {
	cat := `{
	  "acme": {"name":"Acme","api":"https://acme.example/v1","models":{
	    "acme-free-1": {"cost":{"input":0,"output":0}},
	    "acme-paid-1": {"cost":{"input":3,"output":15}},
	    "acme-x:free": {}
	  }},
	  "beta": {"name":"Beta","api":"https://beta.example/v1","models":{
	    "beta-paid": {"pricing":{"prompt":"0.5","completion":"1.5"}}
	  }}
	}`
	got := parseFreeCatalog([]byte(cat))
	if len(got) != 1 || got[0].ID != "acme" {
		t.Fatalf("المزودين المجانيين غلط: %+v", got)
	}
	ids := []string{}
	for _, m := range got[0].Free {
		ids = append(ids, m.ID)
	}
	joined := strings.Join(ids, ",")
	if !strings.Contains(joined, "acme-free-1") || !strings.Contains(joined, "acme-x:free") {
		t.Fatalf("الموديلات المجانية ناقصة: %s", joined)
	}
	if strings.Contains(joined, "acme-paid-1") {
		t.Fatalf("موديل مدفوع دخل: %s", joined)
	}
	if got[0].BaseURL != "https://acme.example/v1" {
		t.Fatalf("الرابط غلط: %q", got[0].BaseURL)
	}
}

// z192: فلتر «مجاني بس» بيشتغل لكل المزودين، ومش بيتعارض مع فلتر المزود نفسه.
func TestZ192FreeOnlyAppliesToEveryProvider(t *testing.T) {
	free := &struct {
		Prompt     any `json:"prompt"`
		Completion any `json:"completion"`
	}{Prompt: "0", Completion: "0"}
	paid := &struct {
		Prompt     any `json:"prompt"`
		Completion any `json:"completion"`
	}{Prompt: "0.2", Completion: "0.4"}
	groq := Provider{ID: "groq", FreeFilter: "all"}
	if !keepFreeModel(groq, true, "llama-3.1-8b", free) {
		t.Fatal("موديل مجاني اترفض ومفتاح مجاني بس شغال")
	}
	if keepFreeModel(groq, true, "llama-3.1-70b", paid) {
		t.Fatal("موديل مدفوع عدى ومفتاح مجاني بس شغال")
	}
	if !keepFreeModel(groq, false, "llama-3.1-70b", paid) {
		t.Fatal("المفتاح مقفول والموديل المدفوع اترفض")
	}
	if !keepFreeModel(groq, true, "some-model:free", nil) {
		t.Fatal("اسم بيقول مجاني ومالوش سعر اترفض")
	}
	or := Provider{ID: "openrouter", FreeFilter: "openrouter_free"}
	if keepFreeModel(or, false, "openai/gpt-4o", nil) {
		t.Fatal("فلتر OpenRouter نفسه مابقاش شغال")
	}
}

// z192: الاكتشاف بيجرب كل موديل لوحده، وبيضيف اللي بيرد بس.
func TestZ192DiscoveryAddsOnlyModelsThatAnswer(t *testing.T) {
	var providerURL string
	prov := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		model, _ := req["model"].(string)
		if model == "acme-good" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"تمام"}}]}`))
			return
		}
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"error":{"message":"no such model"}}`))
	}))
	defer prov.Close()
	providerURL = prov.URL

	cat := `{"acme":{"name":"Acme","api":"` + providerURL + `/v1","models":{
	  "acme-good":{"cost":{"input":0,"output":0}},
	  "acme-dead":{"cost":{"input":0,"output":0}}
	}}}`
	catSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(cat))
	}))
	defer catSrv.Close()

	g := testGW(t)
	g.Providers = []Provider{{ID: "acme", Name: "Acme", BaseURL: providerURL + "/v1", Enabled: true, LimitScope: "account", FreeFilter: "all"}}
	g.Accounts = []Account{{ID: "a1", Provider: "acme", Key: "k", Label: "main", Enabled: true}}
	g.Models = map[string][]string{}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res := g.discoverFreeModels(ctx, catSrv.URL)
	if len(res.Working) != 1 || res.Working[0] != "acme/acme-good" {
		t.Fatalf("الموديل الشغال مش مضبوط: %+v", res)
	}
	if len(res.Failed) != 1 || !strings.Contains(res.Failed[0], "acme-dead") {
		t.Fatalf("الموديل الميت مش متسجل: %+v", res)
	}
	g.mu.Lock()
	got := append([]string(nil), g.Models["acme"]...)
	g.mu.Unlock()
	if len(got) != 1 || got[0] != "acme-good" {
		t.Fatalf("اللي اتضاف غلط: %v", got)
	}
}
