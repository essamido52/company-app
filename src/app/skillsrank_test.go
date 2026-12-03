package app

// Stream B tests: suggestions and experience ordering. Every ordering decision is
// checked through the pure functions, and the endpoints are checked through the
// real mux so the wiring is covered too.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var rankNow = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

func rankGW(t *testing.T) (*Gateway, *http.ServeMux) {
	t.Helper()
	g := testGW(t)
	g.Now = func() time.Time { return rankNow }
	mux := http.NewServeMux()
	g.registerSkillsRank(mux)
	g.registerSkillsRisk(mux)
	return g, mux
}

func rankDo(mux *http.ServeMux, method, path string, body any) *httptest.ResponseRecorder {
	var rd *strings.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = strings.NewReader(string(b))
	} else {
		rd = strings.NewReader("")
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, localReq(method, "http://127.0.0.1"+path, rd))
	return w
}

func rankSeed(t *testing.T, g *Gateway, name string, enabled bool, body string, keywords []string) {
	t.Helper()
	dir := filepath.Join(g.skillsDir(), "rankcoll")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	rel := filepath.Join("rankcoll", name+".md")
	if err := os.WriteFile(filepath.Join(g.skillsDir(), rel), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	items := g.skillsLoadIndex()
	items = append(items, libSkill{Name: name, Collection: "rankcoll", Description: "test skill",
		Keywords: keywords, License: "MIT", Repo: "o/r", Enabled: enabled, Path: rel, Chars: len(body)})
	if err := g.skillsSaveIndex(items); err != nil {
		t.Fatal(err)
	}
}

func rankInjected(t *testing.T, g *Gateway, when string, names ...string) {
	t.Helper()
	g.auditSkillInjection(skillsInjected{Time: when, Scope: "test", Names: names, Chars: 10, Tokens: 3})
}

// The score is injections (2 each, cap 40) + outcome share (50) + recency (10/5).
// No data at all must be 0, not a penalty.
func TestSkillsRankExperienceScore(t *testing.T) {
	now := rankNow
	recent := now.Add(-2 * 24 * time.Hour).Format(time.RFC3339)
	old := now.Add(-60 * 24 * time.Hour).Format(time.RFC3339)

	if got := skillExpScore(skillExp{}, now); got != 0 {
		t.Fatalf("no data should score 0, got %d", got)
	}
	good := skillExp{Name: "a", Injections: 5, Good: 4, Weak: 1, LastInjected: recent}
	if got := skillExpScore(good, now); got != 60 { // 10 + 40 + 10
		t.Fatalf("good skill scored %d, want 60", got)
	}
	weak := skillExp{Name: "b", Injections: 3, Weak: 3, LastInjected: recent}
	if got := skillExpScore(weak, now); got != 16 { // 6 + 0 + 10
		t.Fatalf("weak skill scored %d, want 16", got)
	}
	stale := skillExp{Name: "c", Injections: 5, Good: 4, Weak: 1, LastInjected: old}
	if got := skillExpScore(stale, now); got != 50 {
		t.Fatalf("stale skill scored %d, want 50 (no recency)", got)
	}
	capped := skillExp{Name: "d", Injections: 100, Good: 99, Weak: 1, LastInjected: recent}
	if got := skillExpScore(capped, now); got != 100 {
		t.Fatalf("score must cap at 100, got %d", got)
	}
	if why := skillExpReason(good); !strings.Contains(why, "5") || !strings.Contains(why, "4") {
		t.Fatalf("reason should name the injections and the outcomes: %q", why)
	}
	if why := skillExpReason(skillExp{}); !strings.Contains(why, "مفيش تجربة") {
		t.Fatalf("empty experience should say so neutrally: %q", why)
	}
}

// Match always decides first; experience only orders candidates that match equally.
func TestSkillsRankCandidatesOrderByMatchThenExperience(t *testing.T) {
	now := rankNow
	recent := now.Add(-time.Hour).Format(time.RFC3339)
	exp := map[string]skillExp{
		"a": {Name: "a", Injections: 10, Good: 10, LastInjected: recent},
		"b": {},
	}
	cs := []skillCandidate{{Name: "b", Match: 3}, {Name: "a", Match: 3}, {Name: "c", Match: 6}}
	out := rankSkillCandidates(cs, exp, now)
	if len(out) != 3 {
		t.Fatalf("candidates dropped: %+v", out)
	}
	if out[0].Name != "c" || out[1].Name != "a" || out[2].Name != "b" {
		t.Fatalf("wrong order: %s %s %s", out[0].Name, out[1].Name, out[2].Name)
	}
	if out[1].Final != 3*skillMatchWeight+out[1].Exp || out[1].Exp == 0 {
		t.Fatalf("experience not folded in: %+v", out[1])
	}
	if out[2].Why == "" {
		t.Fatal("every candidate needs a readable reason")
	}
	// one extra match point beats a fully experienced skill
	out = rankSkillCandidates([]skillCandidate{{Name: "a", Match: 3}, {Name: "c", Match: 4}}, exp, now)
	if out[0].Name != "c" {
		t.Fatalf("experience overrode match: %+v", out)
	}
	// same input twice gives the same order
	again := rankSkillCandidates(cs, exp, now)
	for i := range again {
		if again[i].Name != []string{"c", "a", "b"}[i] {
			t.Fatalf("order not stable: %+v", again)
		}
	}
}

// Suggestions come from real task words plus the injection log, and never from a
// skill that is already on.
func TestSkillsRankSuggestionsFromLogs(t *testing.T) {
	now := rankNow
	recent := now.Add(-time.Hour).Format(time.RFC3339)
	items := []libSkill{
		{Name: "web-security", Collection: "sec", Keywords: []string{"xss", "csrf"}},
		{Name: "code-review", Collection: "dev", Keywords: []string{"review"}, Enabled: true},
		{Name: "k8s", Collection: "ops", Keywords: []string{"kubernetes"}},
		{Name: "writing", Collection: "docs", Keywords: []string{"write"}},
	}
	texts := []string{"عندي مشكلة xss في الفورم", "تاني xss النهاردة", "xss تالت مرة", "اكتب تقرير قصير"}
	injected := []skillsInjected{{Time: recent, Scope: "demo", Names: []string{"k8s"}}}

	sugg, n := skillSuggestions(items, injected, nil, texts, now, 10)
	if n != 4 {
		t.Fatalf("task text count wrong: %d", n)
	}
	names := make([]string, 0, len(sugg))
	for _, s := range sugg {
		names = append(names, s.Name)
	}
	want := []string{"web-security", "writing", "k8s"}
	if len(names) != len(want) {
		t.Fatalf("suggestions = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("suggestions = %v, want %v", names, want)
		}
	}
	if sugg[0].Score <= sugg[1].Score || sugg[1].Score <= sugg[2].Score {
		t.Fatalf("scores not ordered: %+v", sugg)
	}
	joined := strings.Join(sugg[0].Reasons, " | ")
	if !strings.Contains(joined, "xss") || !strings.Contains(joined, "3") {
		t.Fatalf("reason should name the repeated word and its count: %q", joined)
	}
	// the Arabic word for an English keyword is what actually matched
	if got := strings.Join(sugg[1].MatchedWords, ","); got != "اكتب" {
		t.Fatalf("arabic synonym match = %q, want اكتب", got)
	}
	if len(sugg) > 0 && sugg[2].Injections != 1 {
		t.Fatalf("injection count missing: %+v", sugg[2])
	}
	// limit is respected
	if one, _ := skillSuggestions(items, injected, nil, texts, now, 1); len(one) != 1 {
		t.Fatalf("limit ignored: %d rows", len(one))
	}
	// nothing to go on: no suggestions, no invented reasons
	if empty, _ := skillSuggestions(items, nil, nil, nil, now, 10); len(empty) != 0 {
		t.Fatalf("suggested without evidence: %+v", empty)
	}
}

// The endpoint reads the owner's real messages as task texts and ignores the
// company's replies.
func TestSkillsRankSuggestionsEndpoint(t *testing.T) {
	g, mux := rankGW(t)
	rankSeed(t, g, "web-security", false, "# Web security\nxss", []string{"xss"})
	rankSeed(t, g, "code-review", true, "# Code review", []string{"review"})
	rankSeed(t, g, "k8s", false, "# k8s", []string{"kubernetes"})
	for _, txt := range []string{"عندي مشكلة xss في الفورم", "xss رجع تاني", "صلح xss في الصفحة"} {
		if _, err := g.Mem.DB.Exec(`INSERT INTO chat_msgs(project,ts,who,text) VALUES('demo','t','user',?)`, txt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := g.Mem.DB.Exec(`INSERT INTO chat_msgs(project,ts,who,text) VALUES('demo','t','company','رد فيه xss xss xss')`); err != nil {
		t.Fatal(err)
	}
	rankInjected(t, g, rankNow.Add(-time.Hour).Format(time.RFC3339), "k8s")

	w := rankDo(mux, "GET", "/api/skills/suggestions", nil)
	if w.Code != 200 {
		t.Fatalf("suggestions: %d %s", w.Code, w.Body.String())
	}
	var res struct {
		Items     []skillSuggestion `json:"items"`
		Count     int               `json:"count"`
		TaskTexts int               `json:"task_texts"`
		Hint      string            `json:"hint"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.TaskTexts != 3 {
		t.Fatalf("company replies must not count as task texts: %d", res.TaskTexts)
	}
	if res.Count == 0 || res.Items[0].Name != "web-security" {
		t.Fatalf("wrong suggestions: %s", w.Body.String())
	}
	if !strings.Contains(strings.Join(res.Items[0].Reasons, " | "), "موجودة في") {
		t.Fatalf("reason not readable: %+v", res.Items[0])
	}
	for _, s := range res.Items {
		if s.Name == "code-review" {
			t.Fatal("an enabled skill was suggested")
		}
	}
	// an empty install answers with a neutral hint, not an error
	g2, mux2 := rankGW(t)
	_ = g2
	w = rankDo(mux2, "GET", "/api/skills/suggestions", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "hint") {
		t.Fatalf("empty state should be a neutral hint: %d %s", w.Code, w.Body.String())
	}
}

// The rank endpoint shows the injection order for one task, so the experience
// weighting is visible instead of buried in the prompt build.
func TestSkillsRankEndpointOrdersTaskCandidates(t *testing.T) {
	g, mux := rankGW(t)
	rankSeed(t, g, "web-security", true, "# a\nxss", []string{"xss"})
	rankSeed(t, g, "xss-basics", true, "# b\nxss", []string{"xss"})
	rankSeed(t, g, "off-skill", false, "# c\nxss", []string{"xss"})
	rankInjected(t, g, rankNow.Add(-time.Hour).Format(time.RFC3339), "xss-basics")

	w := rankDo(mux, "GET", "/api/skills/rank?task=xss", nil)
	if w.Code != 200 {
		t.Fatalf("rank: %d %s", w.Code, w.Body.String())
	}
	var res struct {
		Items   []skillCandidate `json:"items"`
		Count   int              `json:"count"`
		Enabled int              `json:"enabled"`
		Hint    string           `json:"hint"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Count != 2 || res.Enabled != 2 {
		t.Fatalf("candidates should be the two enabled skills: %s", w.Body.String())
	}
	if res.Items[0].Name != "xss-basics" {
		t.Fatalf("experience did not break the tie: %s", w.Body.String())
	}
	if res.Items[0].Exp == 0 || res.Items[0].Final != res.Items[0].Match*skillMatchWeight+res.Items[0].Exp {
		t.Fatalf("candidate fields wrong: %+v", res.Items[0])
	}
	for _, c := range res.Items {
		if c.Name == "off-skill" {
			t.Fatal("a disabled skill was ranked for injection")
		}
	}
	// no task: neutral hint, no candidates
	w = rankDo(mux, "GET", "/api/skills/rank", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "hint") {
		t.Fatalf("missing task should be a neutral hint: %d %s", w.Code, w.Body.String())
	}
}
