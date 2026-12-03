package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func s2mux(t *testing.T) (*Gateway, *http.ServeMux) {
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerStream2(mux)
	return g, mux
}

func s2do(mux *http.ServeMux, method, url string, body any) *httptest.ResponseRecorder {
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	r := httptest.NewRequest(method, url, rd)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func TestSpecializeClassify(t *testing.T) {
	_, mux := s2mux(t)
	cases := map[string]string{
		"اكتب كود python يقرا ملف":              "code",
		"ترجم الجملة دي إلى الإنجليزية":         "translation",
		"Translate this to Arabic":              "translation",
		"حلل المبيعات وقارن بين الشهور":         "analysis",
		"صباح الخير":                            "general",
		"fix this bug:\n```go\nfunc a(){}\n```": "code",
	}
	for p, want := range cases {
		w := s2do(mux, "POST", "/api/specialize/classify", map[string]string{"prompt": p})
		var o struct{ Type string }
		json.Unmarshal(w.Body.Bytes(), &o)
		if o.Type != want {
			t.Errorf("%q: got %s want %s", p, o.Type, want)
		}
	}
	if w := s2do(mux, "GET", "/api/specialize/classify", nil); w.Code != 405 {
		t.Errorf("GET should be 405, got %d", w.Code)
	}
}

func TestSpecializeLearnsFromRecordsAndLogs(t *testing.T) {
	g, mux := s2mux(t)
	// no data anywhere: empty ranking, not invented
	w := s2do(mux, "GET", "/api/specialize/recommend?type=code", nil)
	if !strings.Contains(w.Body.String(), `"best":""`) {
		t.Fatalf("expected no best: %s", w.Body.String())
	}
	// baseline from a real-format request log
	os.MkdirAll(g.P.Logs(), 0o755)
	le, _ := json.Marshal(logEntry{Requested: "auto", Result: "ok", Ms: 900, Attempts: []attemptLog{{Provider: "p", Model: "base-m", Status: 200}}})
	os.WriteFile(filepath.Join(g.P.Logs(), "gateway-2026-12-03.jsonl"), append(le, '\n'), 0o644)
	w = s2do(mux, "GET", "/api/specialize/recommend?type=code", nil)
	if !strings.Contains(w.Body.String(), "request-logs-baseline") || !strings.Contains(w.Body.String(), `"best":"base-m"`) {
		t.Fatalf("baseline: %s", w.Body.String())
	}
	// recorded outcomes: A good at code, B bad at code but good at translation
	rec := func(m, p string, ok bool) {
		if w := s2do(mux, "POST", "/api/specialize/record", map[string]any{"model": m, "prompt": p, "ok": ok, "ms": 1000}); w.Code != 200 {
			t.Fatalf("record %d %s", w.Code, w.Body.String())
		}
	}
	for i := 0; i < 4; i++ {
		rec("A", "اكتب كود لدالة", true)
		rec("B", "اكتب كود لدالة", i == 0)
		rec("B", "ترجم ده", true)
	}
	var o struct {
		Best, Source string
		Ranking      []specRank
	}
	w = s2do(mux, "GET", "/api/specialize/recommend?type=code", nil)
	json.Unmarshal(w.Body.Bytes(), &o)
	if o.Best != "A" || o.Source != "recorded-outcomes" || len(o.Ranking) != 2 {
		t.Fatalf("code: %s", w.Body.String())
	}
	w = s2do(mux, "GET", "/api/specialize/recommend?type=translation", nil)
	json.Unmarshal(w.Body.Bytes(), &o)
	if o.Best != "B" {
		t.Fatalf("translation: %s", w.Body.String())
	}
	// stats and validation; prompt text must never be stored
	w = s2do(mux, "GET", "/api/specialize/stats", nil)
	if !strings.Contains(w.Body.String(), `"code"`) {
		t.Fatalf("stats: %s", w.Body.String())
	}
	b, _ := os.ReadFile(g.specPath())
	if strings.Contains(string(b), "اكتب") {
		t.Fatal("prompt text was stored")
	}
	if w := s2do(mux, "POST", "/api/specialize/record", map[string]any{"prompt": "x"}); w.Code != 400 {
		t.Errorf("missing model should be 400, got %d", w.Code)
	}
	if w := s2do(mux, "POST", "/api/specialize/record", map[string]any{"model": "A", "type": "zzz"}); w.Code != 400 {
		t.Errorf("bad type should be 400, got %d", w.Code)
	}
	if w := s2do(mux, "GET", "/api/specialize/recommend?type=zzz", nil); w.Code != 400 {
		t.Errorf("bad type recommend should be 400, got %d", w.Code)
	}
}

func TestSpecializeSkillsLog(t *testing.T) {
	g, mux := s2mux(t)
	if w := s2do(mux, "POST", "/api/skills/log", map[string]any{"model": "A"}); w.Code != 400 {
		t.Fatalf("want 400 got %d", w.Code)
	}
	if w := s2do(mux, "POST", "/api/skills/log", map[string]any{"model": "A", "skill": "Arabic", "level": "x"}); w.Code != 400 {
		t.Fatalf("bad level want 400 got %d", w.Code)
	}
	if w := s2do(mux, "POST", "/api/skills/log", map[string]any{"model": "A", "skill": "Arabic", "note": "رد سليم"}); w.Code != 200 {
		t.Fatalf("log %d", w.Code)
	}
	for i := 0; i < 6; i++ {
		g.specAppend(specEvent{Type: "code", Model: "A", OK: true, Ms: 10})
		g.specAppend(specEvent{Type: "code", Model: "B", OK: false})
	}
	w := s2do(mux, "POST", "/api/skills/derive", nil)
	if !strings.Contains(w.Body.String(), `"level":"good"`) || !strings.Contains(w.Body.String(), `"level":"weak"`) {
		t.Fatalf("derive: %s", w.Body.String())
	}
	w = s2do(mux, "POST", "/api/skills/derive", nil) // idempotent
	if !strings.Contains(w.Body.String(), `"added":[]`) {
		t.Fatalf("derive twice: %s", w.Body.String())
	}
	w = s2do(mux, "GET", "/api/skills/derived?model=A", nil)
	var o struct{ Items []skillEntry }
	json.Unmarshal(w.Body.Bytes(), &o)
	if len(o.Items) != 2 {
		t.Fatalf("A items: %s", w.Body.String())
	}
}

func TestSpecializeOfflineQueue(t *testing.T) {
	g, mux := s2mux(t)
	online := false
	queueMu.Lock()
	queueOnline[g] = func() bool { return online }
	queueMu.Unlock()
	body := map[string]any{"path": "/v1/chat/completions", "body": map[string]any{"model": "m1", "stream": true, "messages": []any{map[string]string{"role": "user", "content": "hi"}}}}
	if w := s2do(mux, "POST", "/api/queue/submit", map[string]any{"path": "/api/keys", "body": map[string]any{}}); w.Code != 400 {
		t.Fatalf("non-/v1 path must be rejected, got %d", w.Code)
	}
	w := s2do(mux, "POST", "/api/queue/submit", body)
	if w.Code != 202 {
		t.Fatalf("offline submit want 202 got %d %s", w.Code, w.Body.String())
	}
	var sub struct{ ID string }
	json.Unmarshal(w.Body.Bytes(), &sub)
	if w := s2do(mux, "POST", "/api/queue/flush", nil); !strings.Contains(w.Body.String(), `"online":false`) {
		t.Fatalf("flush offline: %s", w.Body.String())
	}
	// stream was forced off in the stored body
	b, _ := os.ReadFile(g.queuePath())
	if !strings.Contains(string(b), `"stream":false`) {
		t.Fatalf("stored body: %s", b)
	}
	// second one gets canceled
	w = s2do(mux, "POST", "/api/queue/submit", body)
	var sub2 struct{ ID string }
	json.Unmarshal(w.Body.Bytes(), &sub2)
	if w := s2do(mux, "POST", "/api/queue/cancel", map[string]string{"id": sub2.ID}); w.Code != 200 {
		t.Fatalf("cancel %d", w.Code)
	}
	if w := s2do(mux, "POST", "/api/queue/cancel", map[string]string{"id": "nope"}); w.Code != 404 {
		t.Fatalf("cancel unknown want 404 got %d", w.Code)
	}
	// internet returns: the gateway has no providers configured, so replay gets a real 5xx from
	// the gateway, the item stays queued with attempts counted.
	online = true
	if n := g.queueFlush(); n != 0 {
		t.Fatalf("no provider, nothing can be delivered, got %d", n)
	}
	w = s2do(mux, "GET", "/api/queue/list", nil)
	var l struct{ Items []queueItem }
	json.Unmarshal(w.Body.Bytes(), &l)
	var first queueItem
	for _, it := range l.Items {
		if it.ID == sub.ID {
			first = it
		}
	}
	if first.Status != "queued" || first.Attempts != 1 || first.Code < 500 {
		t.Fatalf("after failed replay: %+v", first)
	}
	// now a working provider: replay must deliver and store the result
	srv := httptest.NewServer(ok("m1"))
	defer srv.Close()
	setup(g, []Provider{{ID: "p", BaseURL: srv.URL, Enabled: true, LimitScope: "account", RotateAccounts: true, CooldownSec: 60}}, []Account{{ID: "a", Provider: "p", Key: "K", Enabled: true}}, map[string][]string{"p": {"m1"}})
	if n := g.queueFlush(); n != 1 {
		w = s2do(mux, "GET", "/api/queue/list", nil)
		t.Fatalf("expected 1 delivered, got %d: %s", n, w.Body.String())
	}
	w = s2do(mux, "GET", "/api/queue/list", nil)
	json.Unmarshal(w.Body.Bytes(), &l)
	for _, it := range l.Items {
		if it.ID == sub.ID && (it.Status != "done" || it.Result == "") {
			t.Fatalf("not done: %+v", it)
		}
	}
	// online submit goes straight through
	w = s2do(mux, "POST", "/api/queue/submit", body)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"sent":true`) {
		t.Fatalf("online submit: %d %s", w.Code, w.Body.String())
	}
	if w := s2do(mux, "GET", "/api/queue/status", nil); !strings.Contains(w.Body.String(), `"done"`) {
		t.Fatalf("status: %s", w.Body.String())
	}
}
