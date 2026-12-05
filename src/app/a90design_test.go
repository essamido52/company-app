package app

// 90 + 157: the catalog is design ideas to learn from, not templates to copy. The rule that
// makes it more than words: every idea has to point at something in this tree that really
// carries it, and the brief the program writes has to quote the values the running page
// really has. An idea whose trace is missing fails here instead of living on as a claim.

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestEveryDesignIdeaHasATraceInTheCode(t *testing.T) {
	seen := map[string]bool{}
	for _, idea := range designIdeas() {
		if seen[idea.ID] {
			t.Fatalf("فكرة مكررة: %s", idea.ID)
		}
		seen[idea.ID] = true
		if idea.Domain == "" || idea.Title == "" || idea.Lesson == "" || idea.Apply == "" {
			t.Errorf("%s: فكرة ناقصة", idea.ID)
		}
		if idea.File == "" || idea.Token == "" {
			t.Errorf("%s: فكرة من غير أثر في الكود — دي كلام مش تصميم", idea.ID)
			continue
		}
		b, err := os.ReadFile(idea.File)
		if err != nil {
			t.Errorf("%s: الأثر بيشاور على %s اللي مش موجود", idea.ID, idea.File)
			continue
		}
		if !strings.Contains(string(b), idea.Token) {
			t.Errorf("%s: %s مفيش فيه %q، يعني الفكرة مش مطبَّقة فعلًا", idea.ID, idea.File, idea.Token)
		}
	}
	if len(seen) < 8 {
		t.Fatalf("%d فكرة بس", len(seen))
	}
}

func TestTheCatalogCoversTheFourKindsOfDesign(t *testing.T) {
	count := map[string]int{}
	for _, i := range designIdeas() {
		count[i.Domain]++
	}
	for _, d := range []string{"app", "site", "video", "image"} {
		if count[d] < 2 {
			t.Errorf("المجال %s فيه %d أفكار، والمطلوب فكرتين على الأقل", d, count[d])
		}
	}
}

func TestTheBriefQuotesTheValuesThePageReallyHas(t *testing.T) {
	page, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	hex := regexp.MustCompile(`--g:(#[0-9a-fA-F]{6})`).FindStringSubmatch(string(page))
	if len(hex) != 2 {
		t.Fatalf("مش لاقي توكن --g في الصفحة")
	}
	brief := designBriefMarkdown("demo", string(page))
	if !strings.Contains(brief, hex[1]) {
		t.Fatalf("الموجز مش فيه لون النجاح الحقيقي %s", hex[1])
	}
	for _, idea := range designIdeas() {
		if !strings.Contains(brief, idea.Title) {
			t.Errorf("الموجز مش فيه الفكرة %s", idea.ID)
		}
	}
	if strings.Count(brief, "الأثر في الكود") != len(designIdeas()) {
		t.Errorf("كل فكرة لازم يكون معاها أثرها في الموجز")
	}
}

func TestTheDesignRoutesServeTheCatalogAndWriteTheBrief(t *testing.T) {
	g := testGW(t)
	get := func(u string) *httptest.ResponseRecorder {
		r := localReq("GET", u, nil)
		r.Header.Set("X-Owner-Token", g.ownerToken)
		w := httptest.NewRecorder()
		g.Handler().ServeHTTP(w, r)
		return w
	}
	w := get("http://127.0.0.1/api/design/ideas")
	if w.Code != 200 {
		t.Fatalf("code %d: %s", w.Code, w.Body.String())
	}
	var cat struct {
		Count int          `json:"count"`
		Ideas []designIdea `json:"ideas"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &cat); err != nil {
		t.Fatal(err)
	}
	if cat.Count != len(designIdeas()) || len(cat.Ideas) != cat.Count {
		t.Fatalf("count %d ideas %d", cat.Count, len(cat.Ideas))
	}
	if w := get("http://127.0.0.1/api/design/brief"); w.Code != 405 {
		t.Fatalf("GET على موجز التصميم لازم 405، جاي %d", w.Code)
	}
	if w := call(g, "/api/design/ideas", map[string]any{}); w.Code != 405 {
		t.Fatalf("POST على الكتالوج لازم 405، جاي %d", w.Code)
	}
	r := call(g, "/api/design/brief", map[string]any{"Project": "dp1", "Save": true})
	if r.Code != 200 {
		t.Fatalf("code %d: %s", r.Code, r.Body.String())
	}
	var out struct {
		OK    bool   `json:"ok"`
		Path  string `json:"path"`
		Bytes int    `json:"bytes"`
		Brief string `json:"brief"`
	}
	if err := json.Unmarshal(r.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK || out.Path == "" || out.Bytes == 0 {
		t.Fatalf("الموجز ما اتكتبش: %s", r.Body.String())
	}
	onDisk, err := os.ReadFile(out.Path)
	if err != nil {
		t.Fatalf("الملف مش موجود على الديسك: %v", err)
	}
	if string(onDisk) != out.Brief {
		t.Fatalf("اللي اتكتب مش هو اللي رجع")
	}
	if !strings.Contains(string(onDisk), "## فيديو") || !strings.Contains(string(onDisk), "## صور") {
		t.Fatalf("الموجز لازم يغطي الفيديو والصور")
	}
}

func TestTheWindowOpensTheDesignLibraryAndWritesTheBrief(t *testing.T) {
	page := uiIndex(t)
	for _, want := range []string{"/api/design/ideas", "function drefOpen(", "/api/design/brief", "function drefBrief("} {
		if !strings.Contains(page, want) {
			t.Errorf("الواجهة لازم تفتح المكتبة وتكتب الموجز: ناقص %s", want)
		}
	}
}
