package app

// A18 group 3 (items 1-7): command palette, provider search, bulk account
// toggle, tags/colors/note per account, project clone, window size memory,
// "what you are missing" on the home page. UI wiring is verified by
// page-content greps (uiWant), not a browser run.

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBulkToggleFlipsOnlyTheListedAccounts(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g.Accounts = []Account{
		{ID: "a1", Provider: "openrouter", Label: "واحد", Enabled: true},
		{ID: "a2", Provider: "openrouter", Label: "اتنين", Enabled: true},
		{ID: "a3", Provider: "groq", Label: "تلاتة", Enabled: true},
	}
	code, out := a63Call(t, g, (*Gateway).registerBulkToggle, "POST", "/api/accounts/toggle-bulk", `{"ids":["a1","a2","ghost"],"enabled":false}`)
	if code != 200 {
		t.Fatalf("bulk toggle must succeed: %d %v", code, out)
	}
	if out["changed"] != float64(2) || out["missing"] != float64(1) {
		t.Fatalf("changed/missing counts: %v", out)
	}
	for _, a := range g.Accounts {
		want := a.ID == "a3"
		if a.Enabled != want {
			t.Fatalf("account %s enabled=%v want %v", a.ID, a.Enabled, want)
		}
	}
	// the change must be saved, not just in memory
	g2, err := newTestGateway(t, g.P.Root)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range g2.Accounts {
		if a.ID == "a1" && a.Enabled {
			t.Fatal("the bulk disable must be persisted")
		}
	}
	// empty id list is a 400, not a silent success
	code, _ = a63Call(t, g, (*Gateway).registerBulkToggle, "POST", "/api/accounts/toggle-bulk", `{"ids":[],"enabled":true}`)
	if code != 400 {
		t.Fatalf("an empty id list is a 400: %d", code)
	}
}

func TestAccountMetaSetGetCleanAnd404(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g.Accounts = []Account{{ID: "a1", Provider: "openrouter", Label: "واحد", Enabled: true}}
	code, _ := a63Call(t, g, (*Gateway).registerAccountMeta, "POST", "/api/accounts/meta/set", `{"id":"ghost","note":"x"}`)
	if code != 404 {
		t.Fatalf("an unknown account is a 404: %d", code)
	}
	code, out := a63Call(t, g, (*Gateway).registerAccountMeta, "POST", "/api/accounts/meta/set",
		`{"id":"a1","tags":["رئيسي"," احتياطي "],"color":"#22c55e","note":"المفتاح الأساسي"}`)
	if code != 200 {
		t.Fatalf("meta set must succeed: %d %v", code, out)
	}
	_, out = a63Call(t, g, (*Gateway).registerAccountMeta, "GET", "/api/accounts/meta", "")
	m, ok := out["meta"].(map[string]any)
	if !ok {
		t.Fatalf("meta must come back: %v", out)
	}
	e, ok := m["a1"].(map[string]any)
	if !ok || e["color"] != "#22c55e" || e["note"] != "المفتاح الأساسي" {
		t.Fatalf("the meta must round-trip: %v", m)
	}
	if tags, _ := e["tags"].([]any); len(tags) != 2 || tags[0] != "رئيسي" || tags[1] != "احتياطي" {
		t.Fatalf("tags are trimmed and kept in order: %v", e["tags"])
	}
	// an emptied entry is deleted, not kept as {}
	code, _ = a63Call(t, g, (*Gateway).registerAccountMeta, "POST", "/api/accounts/meta/set", `{"id":"a1","tags":[],"color":"","note":""}`)
	if code != 200 {
		t.Fatal(code)
	}
	_, out = a63Call(t, g, (*Gateway).registerAccountMeta, "GET", "/api/accounts/meta", "")
	m, _ = out["meta"].(map[string]any)
	if _, there := m["a1"]; there {
		t.Fatalf("an emptied entry must be deleted: %v", m)
	}
}

func TestProjectCloneCopiesFilesAndPlanWithoutGit(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(g.projectPath("src1"), ".git"), 0o755)
	os.WriteFile(filepath.Join(g.projectPath("src1"), ".git", "ORIGINAL-MARKER"), []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(g.projectPath("src1"), ".zaynox-backups"), 0o755)
	os.WriteFile(filepath.Join(g.projectPath("src1"), ".zaynox-backups", "old.zip"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(g.projectPath("src1"), "main.py"), []byte("print(1)\n"), 0o644)
	if _, err := g.Mem.DB.Exec(`INSERT INTO plan_items(project,num,phase,step,text,text_hash,status,updated) VALUES(?,?,?,?,?,?,?,?)`,
		"src1", 1, "مرحلة 1", "خطوة", "اعمل كده", sha([]byte("اعمل كده")), "done", now()); err != nil {
		t.Fatal(err)
	}
	code, out := a63Call(t, g, (*Gateway).registerProjectClone, "POST", "/api/project/clone", `{"from":"src1","to":"dst1"}`)
	if code != 200 {
		t.Fatalf("clone must succeed: %d %v", code, out)
	}
	if _, err := os.Stat(filepath.Join(g.projectPath("dst1"), "main.py")); err != nil {
		t.Fatalf("the files must be copied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(g.projectPath("dst1"), ".git", "ORIGINAL-MARKER")); err == nil {
		t.Fatal("the old .git is never copied; the clone gets its own history")
	}
	if _, err := os.Stat(filepath.Join(g.projectPath("dst1"), ".zaynox-backups")); err == nil {
		t.Fatal("backup folders are never copied")
	}
	items, err := g.Mem.Ledger("dst1")
	if err != nil || len(items) != 1 || items[0].Text != "اعمل كده" || items[0].Status != "done" {
		t.Fatalf("the plan follows with its status: %+v %v", items, err)
	}
	os.MkdirAll(g.projectPath("taken1"), 0o755)
	code, _ = a63Call(t, g, (*Gateway).registerProjectClone, "POST", "/api/project/clone", `{"from":"src1","to":"taken1"}`)
	if code != 409 {
		t.Fatalf("an existing target is a 409: %d", code)
	}
	code, _ = a63Call(t, g, (*Gateway).registerProjectClone, "POST", "/api/project/clone", `{"from":"ghost1","to":"dst2"}`)
	if code != 404 {
		t.Fatalf("a missing source is a 404: %d", code)
	}
	code, _ = a63Call(t, g, (*Gateway).registerProjectClone, "POST", "/api/project/clone", `{"from":"src1","to":"src1"}`)
	if code != 400 {
		t.Fatalf("same name is a 400: %d", code)
	}
}

func TestWhatsMissingFollowsTheLiveState(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	miss := func() map[string]bool {
		_, out := a63Call(t, g, (*Gateway).registerWhatsMissing, "GET", "/api/whats-missing", "")
		got := map[string]bool{}
		if arr, ok := out["missing"].([]any); ok {
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok {
					if id, ok := m["id"].(string); ok {
						got[id] = true
					}
				}
			}
		}
		return got
	}
	got := miss()
	if !got["accounts"] {
		t.Fatalf("with no accounts the first hint is add an account: %v", got)
	}
	g.Accounts = []Account{{ID: "a1", Provider: "openrouter", Label: "واحد", Enabled: true}}
	got = miss()
	if !got["project"] {
		t.Fatalf("with an account and no project the hint is make a project: %v", got)
	}
	os.MkdirAll(g.projectPath("p1"), 0o755)
	got = miss()
	if !got["spec:p1"] {
		t.Fatalf("a project without a spec gets the spec hint: %v", got)
	}
	spec := []byte("# مواصفات\nنص\n")
	os.WriteFile(filepath.Join(g.projectPath("p1"), "SPEC.md"), spec, 0o644)
	got = miss()
	if !got["approve:p1"] {
		t.Fatalf("an unapproved spec gets the approval hint: %v", got)
	}
	os.WriteFile(filepath.Join(g.projectPath("p1"), ".spec-approved"), []byte(specHash(spec)), 0o644)
	got = miss()
	if !got["plan:p1"] {
		t.Fatalf("an approved spec without a plan gets the plan hint: %v", got)
	}
	if _, err := g.Mem.DB.Exec(`INSERT INTO plan_items(project,num,phase,step,text,text_hash,updated) VALUES(?,?,?,?,?,?,?)`,
		"p1", 1, "م", "س", "اعمل كده", sha([]byte("اعمل كده")), now()); err != nil {
		t.Fatal(err)
	}
	got = miss()
	if got["spec:p1"] || got["approve:p1"] || got["plan:p1"] || got["project"] || got["accounts"] {
		t.Fatalf("covered steps must disappear from the hints: %v", got)
	}
	if !got["run"] {
		t.Fatalf("with everything ready and no events the hint is run: %v", got)
	}
}

func TestA67ToA73UIWiring(t *testing.T) {
	s := uiIndex(t)
	uiWant(t, s,
		// A67 command palette
		"PAL_CMDS", "palOpen()", "palKey(event)", "ctrlKey||e.metaKey", "e.key.toLowerCase()=='k'",
		// A68 provider search
		`id="provq"`, "provqFilter()", "ابحث في قايمة المزودين",
		// A69 bulk toggle
		"bulkAcc(true)", "bulkAcc(false)", "/api/accounts/toggle-bulk", `class="accsel"`,
		// A70 tags/colors/note
		"accMetaEdit('${a.ID}')", "/api/accounts/meta/set", "تاجات مفصولة بفاصلة",
		// A71 clone
		"cloneP()", "/api/project/clone", "نسخة من المشروع",
		// A72 window size
		"win_w", "resizeTo", "moveTo", "حجم النافذة ومكانها",
		// A73 whats-missing
		`id="d_miss"`, "missShow()", "/api/whats-missing", "إيه اللي ناقصك",
	)
}

func TestUIPrefsRemembersTheWindow(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	code, _ := a63Call(t, g, func(g *Gateway, mux *http.ServeMux) { g.regAPI(mux, "/api/uiprefs", g.handleUIPrefs) }, "POST", "/api/uiprefs", `{"win_w":1280,"win_h":800,"win_x":10,"win_y":20}`)
	if code != 200 {
		t.Fatalf("saving the window must succeed: %d", code)
	}
	_, out := a63Call(t, g, func(g *Gateway, mux *http.ServeMux) { g.regAPI(mux, "/api/uiprefs", g.handleUIPrefs) }, "GET", "/api/uiprefs", "")
	win, ok := out["window"].(map[string]any)
	if !ok || win["w"] != float64(1280) || win["h"] != float64(800) || win["x"] != float64(10) || win["y"] != float64(20) {
		t.Fatalf("the window must round-trip: %v", out)
	}
	// absurd values are refused, the old window stays
	code, _ = a63Call(t, g, func(g *Gateway, mux *http.ServeMux) { g.regAPI(mux, "/api/uiprefs", g.handleUIPrefs) }, "POST", "/api/uiprefs", `{"win_w":5,"win_h":99999}`)
	if code != 200 {
		t.Fatal(code)
	}
	_, out = a63Call(t, g, func(g *Gateway, mux *http.ServeMux) { g.regAPI(mux, "/api/uiprefs", g.handleUIPrefs) }, "GET", "/api/uiprefs", "")
	win, _ = out["window"].(map[string]any)
	if win["w"] != float64(1280) || win["h"] != float64(800) {
		t.Fatalf("absurd sizes must not overwrite the saved window: %v", win)
	}
	if !strings.Contains(uiIndex(t), "win_w") {
		t.Fatal("the page must send the window size")
	}
}
