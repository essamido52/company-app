package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestChatSearchFindsAndRanks(t *testing.T) {
	g := testGW(t)
	sess := &chat2Session{ID: "s1", Title: "بناء صفحة تسجيل", Ts: "2026-12-01T10:00:00Z", Msgs: []chat2Msg{
		{Who: "user", Text: "عايز صفحة تسجيل دخول بكلمة سر", Ts: "2026-12-01T10:00:00Z"},
		{Who: "assistant", Text: "هنعمل صفحة تسجيل فيها validation للايميل", Ts: "2026-12-01T10:01:00Z"},
		{Who: "user", Text: "وكمان صفحة تسجيل خروج", Ts: "2026-12-01T10:02:00Z"},
	}}
	if err := g.chat2Save(sess); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	g.registerChatSearch(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, localReq("GET", "http://127.0.0.1/api/search/chat?q=تسجيل&limit=5", nil))
	if rec.Code != 200 {
		t.Fatalf("code %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Count int             `json:"count"`
		Items []chatSearchHit `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Count != 3 || len(out.Items) != 3 {
		t.Fatalf("expected 3 hits, got %d", out.Count)
	}
	if out.Items[0].Snippet == "" || out.Items[0].Session != "s1" {
		t.Fatalf("bad first hit: %+v", out.Items[0])
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, localReq("GET", "http://127.0.0.1/api/search/chat?q=zzzznotfound", nil))
	if rec.Code != 200 {
		t.Fatalf("missing word code %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Count != 0 {
		t.Fatalf("expected no hits, got %d", out.Count)
	}
}

func TestChatSearchStatusEmpty(t *testing.T) {
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerChatSearch(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, localReq("GET", "http://127.0.0.1:8787/api/search/status", nil))
	if rec.Code != 200 {
		t.Fatalf("code %d", rec.Code)
	}
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	if out["sessions"] == nil {
		t.Fatalf("no sessions field: %v", out)
	}
}
