package app

// Tests for stream 5 item 14 (live A/B comparison). One fake provider answers
// per model name, and the comparison runs through the gateway's own proxy, so
// these tests exercise the real path a request takes.

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// s5ABGW: gateway + one fake OpenAI compatible provider that answers "alpha",
// "beta" and 404s anything else, plus this stream's routes on their own mux.
func s5ABGW(t *testing.T) (*Gateway, *httptest.Server) {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/models") {
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{
				{"id": "alpha"}, {"id": "beta"}, {"id": "gamma"},
			}})
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			w.WriteHeader(404)
			return
		}
		var in map[string]any
		json.NewDecoder(r.Body).Decode(&in)
		model, _ := in["model"].(string)
		answer := map[string]string{
			"alpha": "alpha answer one two three",
			"beta":  "beta answer one two three",
		}[model]
		if answer == "" {
			w.WriteHeader(404)
			json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"message": "no such model"}})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"model": model, "choices": []any{
			map[string]any{"message": map[string]string{"role": "assistant", "content": answer}},
		}})
	}))
	t.Cleanup(up.Close)

	g := testGW(t)
	setup(g,
		[]Provider{{ID: "custom", Name: "custom", BaseURL: "{base_url}", Enabled: true, LimitScope: "model", RotateAccounts: true}},
		[]Account{{ID: "a1", Provider: "custom", Label: "k1", Key: "good", Enabled: true, Extra: map[string]string{"base_url": up.URL + "/v1"}}},
		map[string][]string{"custom": {"alpha", "beta", "gamma"}})
	m, err := OpenMemory(g.P.Root)
	if err != nil {
		t.Fatal(err)
	}
	g.Mem = m
	mux := http.NewServeMux()
	g.registerStream5(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return g, srv
}

func s5Record(t *testing.T, out map[string]any) abRecord {
	t.Helper()
	raw, ok := out["record"]
	if !ok {
		t.Fatalf("no record in response: %v", out)
	}
	b, _ := json.Marshal(raw)
	var rec abRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatalf("record not readable: %v", err)
	}
	return rec
}

// both sides really answer, the timing and the word overlap are measured, and
// the comparison is saved so the list endpoint returns it.
func TestABRunComparesTwoLiveModels(t *testing.T) {
	_, srv := s5ABGW(t)
	code, out := xpost(t, srv, "/api/ab/run", `{"prompt":"اكتب سطر واحد","model_a":"alpha","model_b":"beta"}`)
	if code != 200 {
		t.Fatalf("ab run: %d %v", code, out)
	}
	rec := s5Record(t, out)
	if rec.A.Used != "alpha" || rec.B.Used != "beta" {
		t.Fatalf("wrong models answered: A=%q B=%q", rec.A.Used, rec.B.Used)
	}
	if !strings.Contains(rec.A.Text, "alpha answer") || !strings.Contains(rec.B.Text, "beta answer") {
		t.Fatalf("answers not kept: A=%q B=%q", rec.A.Text, rec.B.Text)
	}
	if rec.A.Words != 5 || rec.B.Runes == 0 {
		t.Fatalf("counts wrong: A words %d B runes %d", rec.A.Words, rec.B.Runes)
	}
	// tokens {alpha,answer,one,two,three} vs {beta,answer,one,two,three}: 4/6
	if math.Abs(rec.Similarity-4.0/6.0) > 0.001 {
		t.Fatalf("similarity %v, want %v", rec.Similarity, 4.0/6.0)
	}
	if !strings.Contains(rec.Verdict, "كلمات مشتركة") {
		t.Fatalf("verdict does not explain the overlap: %q", rec.Verdict)
	}
	if out["saved"] != true {
		t.Fatalf("comparison not saved: %v", out)
	}
	code, list := xget(t, srv, "/api/ab/list")
	if code != 200 || list["count"].(float64) != 1 {
		t.Fatalf("list after one run: %d %v", code, list)
	}
	item := list["items"].([]any)[0].(map[string]any)
	if !strings.Contains(item["prompt"].(string), "اكتب سطر واحد") {
		t.Fatalf("saved prompt wrong: %v", item["prompt"])
	}
	// project filter that does not match returns nothing
	if _, only := xget(t, srv, "/api/ab/list?project=other"); only["count"].(float64) != 0 {
		t.Fatalf("project filter ignored: %v", only)
	}
}

// a model that the provider rejects is recorded as failed, and the other side
// is still compared: no invented text, no silent success.
func TestABRunRecordsFailedSide(t *testing.T) {
	_, srv := s5ABGW(t)
	code, out := xpost(t, srv, "/api/ab/run", `{"prompt":"هاي","model_a":"alpha","model_b":"gamma"}`)
	if code != 200 {
		t.Fatalf("ab run with a broken model must still answer: %d %v", code, out)
	}
	rec := s5Record(t, out)
	if rec.A.Error != "" || rec.A.Used != "alpha" {
		t.Fatalf("A should have answered: %+v", rec.A)
	}
	if rec.B.Error == "" {
		t.Fatalf("B should be recorded as failed: %+v", rec.B)
	}
	if rec.B.Text != "" {
		t.Fatalf("failed side must not carry text: %q", rec.B.Text)
	}
	if rec.Similarity != 0 {
		t.Fatalf("similarity with one failed side must stay 0, got %v", rec.Similarity)
	}
	if !strings.Contains(rec.Verdict, "فشل") {
		t.Fatalf("verdict hides the failure: %q", rec.Verdict)
	}
	if _, list := xget(t, srv, "/api/ab/list"); list["count"].(float64) != 1 {
		t.Fatalf("failed comparison not saved: %v", list)
	}
}

func TestABRunValidation(t *testing.T) {
	_, srv := s5ABGW(t)
	if code, _ := xpost(t, srv, "/api/ab/run", `{"prompt":"   ","model_a":"alpha","model_b":"beta"}`); code != 400 {
		t.Fatalf("empty prompt accepted: %d", code)
	}
	if code, _ := xpost(t, srv, "/api/ab/run", `{"prompt":"x","project":"bad name","model_a":"alpha","model_b":"beta"}`); code != 400 {
		t.Fatalf("bad project name accepted: %d", code)
	}
	// GET on a POST endpoint
	if code, _ := xget(t, srv, "/api/ab/run"); code != 405 {
		t.Fatalf("GET on run accepted: %d", code)
	}
}

// the picker lists only models the gateway can really use right now.
func TestABModelsListsUsableModels(t *testing.T) {
	_, srv := s5ABGW(t)
	code, out := xget(t, srv, "/api/ab/models")
	if code != 200 || out["count"].(float64) != 3 {
		t.Fatalf("models: %d %v", code, out)
	}
	ids := map[string]bool{}
	for _, it := range out["items"].([]any) {
		row := it.(map[string]any)
		ids[row["id"].(string)] = true
		if row["provider"].(string) != "custom" {
			t.Fatalf("provider missing: %v", row)
		}
	}
	for _, want := range []string{"custom|alpha", "custom|beta", "custom|gamma"} {
		if !ids[want] {
			t.Fatalf("model %s missing from the picker: %v", want, ids)
		}
	}
}
