package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// 218 part one: a real chat request through the friends' endpoint leaves one
// line with the device, the model, the status and the time it took.
func TestRafeeqLogRecordsRealRequests(t *testing.T) {
	g := testGW(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"x","object":"chat.completion","choices":[{"message":{"role":"assistant","content":"hi"}}]}`))
	}))
	defer srv.Close()
	setup(g, []Provider{{ID: "custom", Name: "custom", BaseURL: "{base_url}", Enabled: true, LimitScope: "model", RotateAccounts: true}},
		[]Account{{ID: "a1", Provider: "custom", Key: "good", Enabled: true, Extra: map[string]string{"base_url": srv.URL + "/v1"}}},
		map[string][]string{"custom": {"alpha"}})
	body, _ := json.Marshal(map[string]any{"model": "alpha", "messages": []any{map[string]string{"role": "user", "content": "hi"}}})
	r := localReq("POST", "http://127.0.0.1/v1/chat/completions", bytes.NewReader(body))
	r.Header.Set("X-Device-Id", "dev-1")
	w := httptest.NewRecorder()
	g.rafeeqChat(w, r)
	if w.Code != 200 {
		t.Fatalf("proxy answered %d: %s", w.Code, w.Body.String())
	}
	events := g.rafeeqLog(10, "")
	if len(events) != 1 {
		t.Fatalf("log has %d lines, want 1", len(events))
	}
	ev := events[0]
	if ev.Device != "dev-1" || ev.Model != "alpha" || ev.Status != 200 || ev.TS == "" {
		t.Fatalf("logged %+v", ev)
	}
	raw, err := os.ReadFile(g.rafeeqLogPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "good") {
		t.Fatalf("the log must never contain the account key")
	}
}

// A friend sees only their own device's lines, and nothing at all without a
// device header.
func TestRafeeqLogKeepsEachFriendToTheirOwnDevice(t *testing.T) {
	g := testGW(t)
	g.logRafeeq(rafeeqEvent{TS: "2026-12-05T10:00:00+02:00", Device: "dev-1", Model: "alpha", Status: 200, MS: 10})
	g.logRafeeq(rafeeqEvent{TS: "2026-12-05T10:01:00+02:00", Device: "dev-2", Model: "beta", Status: 500, MS: 30})
	own := g.rafeeqLog(10, "dev-1")
	if len(own) != 1 || own[0].Device != "dev-1" {
		t.Fatalf("device filter returned %+v", own)
	}
	r := localReq("GET", "http://127.0.0.1/api/rafeeq/log", nil)
	w := httptest.NewRecorder()
	g.handleRafeeqLogFriend(w, r)
	var out struct {
		Events []rafeeqEvent `json:"events"`
		Note   string        `json:"note"`
	}
	json.Unmarshal(w.Body.Bytes(), &out)
	if len(out.Events) != 0 || out.Note == "" {
		t.Fatalf("without a device header the friend got %+v", out)
	}
	r.Header.Set("X-Device-Id", "dev-2")
	w = httptest.NewRecorder()
	g.handleRafeeqLogFriend(w, r)
	json.Unmarshal(w.Body.Bytes(), &out)
	if len(out.Events) != 1 || out.Events[0].Device != "dev-2" {
		t.Fatalf("dev-2 saw %+v", out.Events)
	}
	st := rafeeqStatsOf(g.rafeeqLog(10, ""), "2026-12-05")
	if st.Total != 2 || st.OK != 1 || st.Failed != 1 || st.Today != 2 || st.AvgMS != 20 {
		t.Fatalf("stats %+v", st)
	}
}

// 218 part two: the marketing scope says what is in, what needs him, and what is
// out, and it names the same channels the publisher really uses.
func TestMarketingScopeMatchesTheRealChannels(t *testing.T) {
	g := testGW(t)
	sc := g.mktScope()
	if len(sc.In) < 4 || len(sc.NeedsYou) < 3 || len(sc.Out) < 3 {
		t.Fatalf("scope too thin: %d/%d/%d", len(sc.In), len(sc.NeedsYou), len(sc.Out))
	}
	joined := ""
	for _, it := range sc.In {
		if it.Ar == "" || it.State == "" {
			t.Fatalf("scope item with an empty line: %+v", it)
		}
		joined += it.Ar + " "
	}
	for _, spec := range mcSpecs {
		if !strings.Contains(joined, spec.Name) {
			t.Fatalf("the scope does not mention the %s channel the publisher uses", spec.Name)
		}
	}
	for _, it := range sc.Out {
		if it.Ar == "" || it.State == "" {
			t.Fatalf("out item with an empty line: %+v", it)
		}
	}
	if !strings.Contains(strings.Join(scopeTexts(sc.Out), " "), "Google") {
		t.Fatalf("the scope must say Google stays out")
	}
	mux := http.NewServeMux()
	g.registerMarketing(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	res, err := http.Get(srv.URL + "/api/mkt/scope")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out mktScopeOut
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if len(out.In) != len(sc.In) || out.Note == "" {
		t.Fatalf("handler returned %+v", out)
	}
}

func scopeTexts(items []mktScopeItem) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Ar, it.State)
	}
	return out
}
