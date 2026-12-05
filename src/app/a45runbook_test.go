package app

// 45: the catalog is only worth something if it covers every page and every control it
// names really exists. These tests hold it to that: a page drawn by the window without a
// catalog fails, and a step that sends the owner to a button that is not there fails.

import (
	"encoding/json"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestRunbookHasAPageForEveryPageTheWindowDraws(t *testing.T) {
	page := uiIndex(t)
	re := regexp.MustCompile(`cur=='([a-z]+)'`)
	drawn := map[string]bool{}
	for _, m := range re.FindAllStringSubmatch(page, -1) {
		drawn[m[1]] = true
	}
	if len(drawn) < 15 {
		t.Fatalf("only found %d pages in the window; the check is not reading the pages", len(drawn))
	}
	cats := map[string]bool{}
	for _, p := range runbookPages() {
		cats[p.Key] = true
	}
	for k := range drawn {
		if !cats[k] {
			t.Errorf("الصفحة %q بتترسم ومفيش ليها دليل خطوات", k)
		}
	}
}

func TestRunbookStepsAreNumberedAndNameControlsThatExist(t *testing.T) {
	page := uiIndex(t)
	ids := map[string]bool{}
	for _, m := range regexp.MustCompile(`id="([a-zA-Z_][\w-]*)"`).FindAllStringSubmatch(page, -1) {
		ids[m[1]] = true
	}
	idRe := regexp.MustCompile(`#([a-zA-Z_][\w-]*)`)
	for _, p := range runbookPages() {
		if len(p.Steps) < 2 {
			t.Errorf("%s: %d steps, a catalog with one step is not a catalog", p.Key, len(p.Steps))
		}
		if strings.TrimSpace(p.Title) == "" {
			t.Errorf("%s: no title", p.Key)
		}
		for i, s := range p.Steps {
			if s.N != i+1 {
				t.Errorf("%s: step %d is numbered %d", p.Key, i+1, s.N)
			}
			if strings.TrimSpace(s.Do) == "" || strings.TrimSpace(s.See) == "" || strings.TrimSpace(s.Fix) == "" {
				t.Errorf("%s step %d: every step needs what to do, what you should see, and what to do when it does not happen", p.Key, s.N)
			}
			for _, m := range idRe.FindAllStringSubmatch(s.Do+s.See+s.Fix, -1) {
				if !ids[m[1]] {
					t.Errorf("%s step %d sends the owner to #%s, which the page does not have", p.Key, s.N, m[1])
				}
			}
		}
	}
}

func TestRunbookRouteServesOnePageOrTheWholeCatalog(t *testing.T) {
	g := testGW(t)
	get := func(u string) *httptest.ResponseRecorder {
		r := localReq("GET", u, nil)
		r.Header.Set("X-Owner-Token", g.ownerToken)
		w := httptest.NewRecorder()
		g.Handler().ServeHTTP(w, r)
		return w
	}
	w := get("http://127.0.0.1/api/runbook?page=chat")
	if w.Code != 200 {
		t.Fatalf("code %d: %s", w.Code, w.Body.String())
	}
	var one struct {
		Page runPage `json:"page"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &one); err != nil {
		t.Fatal(err)
	}
	if one.Page.Key != "chat" || len(one.Page.Steps) == 0 {
		t.Fatalf("asked for chat, got %+v", one.Page)
	}
	w = get("http://127.0.0.1/api/runbook")
	var all struct {
		Count int       `json:"count"`
		Pages []runPage `json:"pages"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &all); err != nil {
		t.Fatal(err)
	}
	if all.Count != len(runbookPages()) || len(all.Pages) != all.Count {
		t.Fatalf("count %d pages %d", all.Count, len(all.Pages))
	}
	if w := get("http://127.0.0.1/api/runbook?page=nope"); w.Code != 404 {
		t.Fatalf("an unknown page must be 404, got %d", w.Code)
	}
	if w := call(g, "/api/runbook", map[string]any{}); w.Code != 405 {
		t.Fatalf("POST must be 405, got %d", w.Code)
	}
}

func TestThePageCanOpenTheRunbookForThePageYouAreOn(t *testing.T) {
	page := uiIndex(t)
	if !strings.Contains(page, "/api/runbook?page=") {
		t.Fatalf("the window never asks for the catalog of the page you are on")
	}
	if !strings.Contains(page, "function rbOpen(") {
		t.Fatalf("there is no way to open the catalog from the window")
	}
}
