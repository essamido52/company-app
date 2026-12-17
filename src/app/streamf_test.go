package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fTestGW(t *testing.T) (*Gateway, string) {
	t.Helper()
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := g.projectDir("demo")
	os.MkdirAll(dir, 0o755)
	return g, dir
}

func fWrite(t *testing.T, dir, rel, s string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func fGet(t *testing.T, h http.Handler, method, url, body string) map[string]any {
	t.Helper()
	req := httptest.NewRequest(method, "http://127.0.0.1"+url, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("not json: %s", rec.Body.String())
	}
	return m
}

func fMux(g *Gateway) *http.ServeMux {
	mux := http.NewServeMux()
	g.registerF(mux)
	return mux
}

func TestStreamF1Patterns(t *testing.T) {
	_, dir := fTestGW(t)
	fWrite(t, dir, "a.go", "package a\nfunc f(db *sql.DB, id string) {\n\tdb.Query(\"select * from t where id=\" + id)\n\texec.Command(\"sh\", \"-c\", id)\n\tpassword := \"hunter2hunter2\"\n\t// db.Query(\"x\" + id)\n}\n")
	fWrite(t, dir, "b.py", "import os, pickle\nos.system(cmd)\ncur.execute(f\"select {x}\")\nrequests.get(u, verify=False)\ny = yaml.load(s, Loader=SafeLoader)\napi_key = \"your_api_key_here\"\n")
	fWrite(t, dir, "ok.go", "package a\nfunc g(db *sql.DB) { db.Query(\"select 1 where id=?\", 1) }\n")
	rep := PatScanDir(dir)
	got := map[string]bool{}
	for _, f := range rep.Findings {
		got[f.File+":"+f.Rule] = true
	}
	for _, want := range []string{"a.go:go-sql-concat", "a.go:go-exec-shell", "a.go:go-secret", "b.py:py-os-system", "b.py:py-sql-format", "b.py:py-verify-false"} {
		if !got[want] {
			t.Errorf("missing %s in %+v", want, rep.Findings)
		}
	}
	for k := range got {
		if strings.HasPrefix(k, "ok.go") || k == "b.py:py-yaml-load" || k == "b.py:py-secret" {
			t.Errorf("false positive %s", k)
		}
	}
	for _, f := range rep.Findings {
		if f.File == "a.go" && f.Line == 6 {
			t.Error("commented line must be skipped")
		}
	}
	if rep.Engine != "native" || len(rep.Notes) != 0 && strings.Contains(strings.Join(rep.Notes, ""), "خطأ") {
		t.Errorf("engine/notes: %+v", rep)
	}
}

func TestStreamF1Endpoint(t *testing.T) {
	g, dir := fTestGW(t)
	fWrite(t, dir, "a.py", "eval(x)\n")
	h := fMux(g)
	m := fGet(t, h, "GET", "/api/patterns/scan?project=demo", "")
	if m["ok"] != true || !strings.Contains(m["summary"].(string), "ملاحظة") {
		t.Fatalf("%v", m)
	}
	m = fGet(t, h, "GET", "/api/patterns/scan?project=nope", "")
	if m["ok"] != false || m["hint"] == nil {
		t.Fatalf("missing project must give a hint: %v", m)
	}
}

func TestStreamF2Secretscan(t *testing.T) {
	_, dir := fTestGW(t)
	aws := "AKIA" + "QW7RTY2UIO4PLK9J"
	fWrite(t, dir, "cfg.go", "package a\nvar k = \""+aws+"\"\nvar tok = \"ghp_"+strings.Repeat("aB3dE", 8)+"\"\nvar secret = \"Zx9fQ2mLp8Rt4VwK7yH1nB5cD\"\nvar ex = \"AKIA"+"EXAMPLEEXAMPLE12\"\nvar plain = \"hello world\"\n")
	fWrite(t, dir, "x_test.go", "package a\nvar k = \""+aws+"\"\n")
	fWrite(t, dir, ".env", "API_TOKEN=\"your_token_goes_here_please_1234\"\n")
	fWrite(t, dir, "key.pem", "-----BEGIN RSA PRIVATE KEY-----\nabc\n")
	rep := SecretScanDir(dir)
	byFile := map[string][]SecretHit{}
	for _, f := range rep.Files {
		byFile[f.File] = f.Hits
	}
	rules := map[string]bool{}
	for _, h := range byFile["cfg.go"] {
		rules[h.Rule] = true
		if strings.Contains(h.Masked, "QW7RTY2UIO4P") {
			t.Error("secret must be masked")
		}
	}
	if !rules["aws-access-key"] || !rules["github-token"] || !rules["high-entropy"] {
		t.Errorf("cfg.go hits: %+v", byFile["cfg.go"])
	}
	if len(byFile["cfg.go"]) != 3 {
		t.Errorf("EXAMPLE key and plain string must be ignored: %+v", byFile["cfg.go"])
	}
	// a key in a test file is still a key: skipping test files hid exactly the keys that
	// get committed by accident (red team round 3)
	if _, ok := byFile["x_test.go"]; !ok {
		t.Error("a real key inside a test file must be reported")
	}
	if _, ok := byFile[".env"]; ok {
		t.Error("placeholder must be ignored")
	}
	if len(byFile["key.pem"]) != 1 || rep.Ignored < 2 {
		t.Errorf("pem=%v ignored=%d", byFile["key.pem"], rep.Ignored)
	}
	if ssEntropy("aaaa") != 0 || ssEntropy("abcd") < 1.9 {
		t.Error("entropy math")
	}
}

func TestStreamF3StructuralGo(t *testing.T) {
	_, dir := fTestGW(t)
	src := "package a\n\nimport \"fmt\"\n\nfunc f(x int) {\n\tfmt.Println(\"a\", x)\n\tfmt.Println()\n\tfmt.Printf(\"%d\", x)\n\tif x == x {\n\t}\n}\n"
	fWrite(t, dir, "a.go", src)
	rep, err := StructRun(dir, "go", "fmt.Println($$$ARGS)", "log.Println($$$ARGS)", true, false, "")
	if err != nil || len(rep.Matches) != 2 {
		t.Fatalf("%v %+v", err, rep)
	}
	if rep.Matches[0].Replace != `log.Println("a", x)` || rep.Matches[1].Replace != "log.Println()" {
		t.Errorf("%+v", rep.Matches)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.go")); string(b) != src {
		t.Error("preview must not write")
	}
	rep, _ = StructRun(dir, "go", "fmt.Println($$$ARGS)", "log.Println($$$ARGS)", true, true, "")
	b, _ := os.ReadFile(filepath.Join(dir, "a.go"))
	if rep.Applied != 2 || !strings.Contains(string(b), `log.Println("a", x)`) || !strings.Contains(string(b), "fmt.Printf") {
		t.Errorf("apply: %d\n%s", rep.Applied, b)
	}
	// same metavariable must bind consistently
	rep, _ = StructRun(dir, "go", "$A == $A", "", false, false, "")
	if len(rep.Matches) != 1 {
		t.Errorf("$A == $A: %+v", rep.Matches)
	}
	rep, _ = StructRun(dir, "go", "$A == $B", "", false, false, "")
	if len(rep.Matches) != 1 {
		t.Errorf("$A == $B: %+v", rep.Matches)
	}
	if _, err := StructRun(dir, "go", "fmt.Println(", "", false, false, ""); err == nil {
		t.Error("bad pattern must error (as hint at endpoint)")
	}
}

func TestStreamF3StructuralPython(t *testing.T) {
	_, dir := fTestGW(t)
	fWrite(t, dir, "a.py", "print(x)\n# print(y)\nprint(a, b)\nfoo(1)\n")
	rep, err := StructRun(dir, "python", "print($$$A)", "logger.info($$$A)", true, true, "")
	if err != nil || rep.Applied != 2 {
		t.Fatalf("%v %+v", err, rep)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "a.py"))
	if string(b) != "logger.info(x)\n# print(y)\nlogger.info(a, b)\nfoo(1)\n" {
		t.Errorf("%q", b)
	}
	rep, _ = StructRun(dir, "py", "foo($N)", "", false, false, "")
	if len(rep.Matches) != 1 || rep.Matches[0].Binds["N"] != "1" {
		t.Errorf("%+v", rep.Matches)
	}
}

func TestStreamF3AstgrepMissingIsNeutral(t *testing.T) {
	_, dir := fTestGW(t)
	fWrite(t, dir, "a.go", "package a\nfunc f(){ g() }\n")
	t.Setenv("PATH", t.TempDir())
	rep, err := StructRun(dir, "go", "g()", "", false, false, "astgrep")
	if err != nil || rep.Engine != "native" || len(rep.Matches) != 1 || len(rep.Notes) == 0 {
		t.Fatalf("%v %+v", err, rep)
	}
}

func TestStreamF4DepsParseAndOptIn(t *testing.T) {
	g, dir := fTestGW(t)
	fWrite(t, dir, "go.mod", "module x\n\ngo 1.22\n\nrequire (\n\tgithub.com/a/b v1.2.3\n\tgithub.com/c/d v0.1.0 // indirect\n)\nrequire github.com/e/f v2.0.0+incompatible\n")
	fWrite(t, dir, "package.json", `{"dependencies":{"left-pad":"^1.3.0","wild":"*"},"devDependencies":{"jest":"~29.0.0"}}`)
	fWrite(t, dir, "requirements.txt", "flask==2.0.1\nrequests>=2\n# c\nnumpy[extra]==1.2\n")
	deps := DepsCollect(dir)
	if len(deps) != 7 {
		t.Fatalf("want 7 deps got %d: %+v", len(deps), deps)
	}
	// off by default: no network, neutral hint
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++ }))
	defer srv.Close()
	old := osvEndpoint
	osvEndpoint = srv.URL
	defer func() { osvEndpoint = old }()
	rep := g.DepsAudit(context.Background(), dir)
	if calls != 0 || rep.Online || len(rep.Deps) != 7 || len(rep.Notes) != 1 {
		t.Fatalf("opt-out must not call network: calls=%d %+v", calls, rep)
	}
}

func TestStreamF4DepsQueryFakeOSV(t *testing.T) {
	g, dir := fTestGW(t)
	fWrite(t, dir, "requirements.txt", "flask==2.0.1\nsafe==1.0\n")
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 4096)
		n, _ := r.Body.Read(b)
		gotBody = string(b[:n])
		w.Write([]byte(`{"results":[{"vulns":[{"id":"GHSA-1"},{"id":"PYSEC-2"}]},{}]}`))
	}))
	defer srv.Close()
	old := osvEndpoint
	osvEndpoint = srv.URL
	defer func() { osvEndpoint = old }()
	if err := g.fSetOptin("depsaudit", true); err != nil {
		t.Fatal(err)
	}
	rep := g.DepsAudit(context.Background(), dir)
	if !rep.Online || len(rep.Vulns) != 1 || rep.Vulns[0].Name != "flask" || len(rep.Vulns[0].IDs) != 2 {
		t.Fatalf("%+v", rep)
	}
	// only name, ecosystem, version are sent
	for _, bad := range []string{"requirements.txt", dir, "demo", "source"} {
		if strings.Contains(gotBody, bad) {
			t.Errorf("leaked %q in %s", bad, gotBody)
		}
	}
	if !strings.Contains(gotBody, `"name":"flask"`) || !strings.Contains(gotBody, `"ecosystem":"PyPI"`) || !strings.Contains(gotBody, `"version":"2.0.1"`) {
		t.Errorf("body: %s", gotBody)
	}
	// server down -> neutral note, not an error
	srv.Close()
	rep = g.DepsAudit(context.Background(), dir)
	if rep.Online || len(rep.Notes) == 0 {
		t.Errorf("%+v", rep)
	}
}

func TestStreamF4OptinEndpoint(t *testing.T) {
	g, _ := fTestGW(t)
	h := fMux(g)
	m := fGet(t, h, "GET", "/api/f/optin", "")
	o := m["optin"].(map[string]any)
	if o["depsaudit"] != false || o["docslookup"] != false {
		t.Fatalf("must default off: %v", m)
	}
	fGet(t, h, "POST", "/api/f/optin?feature=depsaudit&enabled=1", "")
	if !g.fOptin("depsaudit") || g.fOptin("docslookup") {
		t.Error("toggle")
	}
	m = fGet(t, h, "POST", "/api/f/optin?feature=bogus", "")
	if m["ok"] != false {
		t.Error("unknown feature")
	}
}

func TestStreamF5LintGate(t *testing.T) {
	_, dir := fTestGW(t)
	t.Setenv("PATH", os.Getenv("PATH"))
	fWrite(t, dir, "go.mod", "module demo\n\ngo 1.22\n")
	fWrite(t, dir, "ok.go", "package demo\n\nfunc A() int { return 1 }\n")
	rep := LintGateRun(dir)
	if !rep.Pass || !strings.HasPrefix(rep.Engine, "native") && rep.Engine != "golangci-lint" {
		t.Fatalf("clean project must pass: %+v", rep)
	}
	fWrite(t, dir, "bad.go", "package demo\nfunc B( ) {\nx:=1\n_=x\n}\n")
	fWrite(t, dir, "sec.go", "package demo\n\nimport \"crypto/tls\"\n\nvar C = &tls.Config{InsecureSkipVerify: true}\n")
	rep = LintGateRun(dir)
	if rep.Pass {
		t.Fatalf("must fail: %+v", rep)
	}
	if rep.Engine == "golangci-lint" {
		t.Skip("ENV-SKIP: golangci-lint present, native fallback assertions skipped")
	}
	srcs := map[string]bool{}
	for _, i := range rep.Issues {
		srcs[i.Source] = true
	}
	if !srcs["gofmt"] || !srcs["patterns/go-tls-skip"] {
		t.Errorf("%+v", rep.Issues)
	}
	// syntax error is reported, not crashed
	fWrite(t, dir, "syn.go", "package demo\nfunc (\n")
	rep = LintGateRun(dir)
	found := false
	for _, i := range rep.Issues {
		if i.File == "syn.go" {
			found = true
		}
	}
	if !found {
		t.Error("syntax error not reported")
	}
}

func TestStreamF5NoGoNeutral(t *testing.T) {
	_, dir := fTestGW(t)
	rep := LintGateRun(dir)
	if !rep.Pass || rep.Engine != "none" || len(rep.Notes) == 0 {
		t.Fatalf("%+v", rep)
	}
}

func TestStreamF6Replay(t *testing.T) {
	g, _ := fTestGW(t)
	counter := 0
	app := http.NewServeMux()
	app.HandleFunc("/api/thing", func(w http.ResponseWriter, r *http.Request) {
		counter++
		jsonOut(w, map[string]any{"name": "x", "id": counter, "created": time.Now().UnixNano()})
	})
	app.HandleFunc("/api/echo", func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 100)
		n, _ := r.Body.Read(b)
		jsonOut(w, map[string]any{"got": string(b[:n])})
	})
	if _, did, err := g.ReplayRecord(app, "thing", "GET", "/api/thing", ""); !did || err != nil {
		t.Fatal(did, err)
	}
	if _, did, _ := g.ReplayRecord(app, "echo", "POST", "/api/echo", "hi"); !did {
		t.Fatal("echo")
	}
	if _, did, _ := g.ReplayRecord(app, "chat", "POST", "/v1/chat/completions", "{}"); did {
		t.Fatal("network routes must not be recorded live")
	}
	res := g.ReplayRun(app)
	for _, r := range res {
		if r.Result != "same" {
			t.Errorf("volatile fields must be ignored: %+v", r)
		}
	}
	// regression: behaviour changed
	app2 := http.NewServeMux()
	app2.HandleFunc("/api/thing", func(w http.ResponseWriter, r *http.Request) { jsonOut(w, map[string]any{"name": "CHANGED"}) })
	res = g.ReplayRun(app2)
	m := map[string]string{}
	for _, r := range res {
		m[r.Name] = r.Result
	}
	if m["thing"] != "different" || m["echo"] != "different" {
		t.Errorf("%v", m)
	}
	if len(g.ReplayList()) != 2 {
		t.Error("list")
	}
}

func TestStreamF6ReplayEndpoints(t *testing.T) {
	g, _ := fTestGW(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/hello", func(w http.ResponseWriter, r *http.Request) { jsonOut(w, map[string]any{"hi": 1}) })
	g.registerReplay(mux)
	m := fGet(t, mux, "GET", "/api/replay/run", "")
	if m["hint"] == nil {
		t.Errorf("empty replay must hint: %v", m)
	}
	m = fGet(t, mux, "POST", "/api/replay/record", `{"name":"hello","path":"/api/hello"}`)
	if m["ok"] != true {
		t.Fatalf("%v", m)
	}
	m = fGet(t, mux, "POST", "/api/replay/record", `{"name":"bad name!","path":"/api/hello"}`)
	if m["ok"] != false {
		t.Error("bad name")
	}
	m = fGet(t, mux, "GET", "/api/replay/run", "")
	if m["ok"] != true || !strings.Contains(m["summary"].(string), "0 اختلف") {
		t.Errorf("%v", m)
	}
}

func TestStreamF7Teamroles(t *testing.T) {
	g, _ := fTestGW(t)
	team := TeamFile{
		Roles: []TeamRole{
			{Name: "tester", Duty: "اختبار", Tier: 3, DependsOn: []string{"coder"}},
			{Name: "coder", Duty: "كتابة الكود", Tier: 1, DependsOn: []string{"architect"}},
			{Name: "architect", Duty: "التصميم", Tier: 1},
		},
		Tasks: []TeamTask{{"اختبر", "tester"}, {"اكتب", "coder"}, {"صمم", "architect"}, {"ب", "tester"}},
	}
	pl := TeamPlan(team)
	if strings.Join(pl.RoleOrder, ",") != "architect,coder,tester" || len(pl.Problems) != 0 {
		t.Fatalf("%+v", pl)
	}
	if pl.Tasks[0].Role != "architect" || pl.Tasks[1].Role != "coder" || pl.Tasks[2].Title != "اختبر" || pl.Tasks[3].Title != "ب" {
		t.Errorf("task order (stable): %+v", pl.Tasks)
	}
	cyc := TeamFile{Roles: []TeamRole{{"a", "x", 1, []string{"b"}}, {"b", "y", 1, []string{"a"}}}}
	if p := TeamPlan(cyc); len(p.Problems) == 0 || len(p.RoleOrder) != 2 {
		t.Errorf("cycle: %+v", p)
	}
	bad := TeamFile{Roles: []TeamRole{{"a", "", 0, []string{"zz"}}}, Tasks: []TeamTask{{"t", "nobody"}}}
	if len(TeamValidate(bad)) < 4 {
		t.Errorf("%v", TeamValidate(bad))
	}
	h := fMux(g)
	m := fGet(t, h, "GET", "/api/teamroles?project=demo", "")
	if m["found"] != false || m["hint"] == nil {
		t.Errorf("no team yet = hint: %v", m)
	}
	b, _ := json.Marshal(team)
	m = fGet(t, h, "POST", "/api/teamroles?project=demo", string(b))
	if m["ok"] != true {
		t.Fatalf("%v", m)
	}
	loaded, found, err := g.TeamLoad("demo")
	if err != nil || !found || len(loaded.Roles) != 3 {
		t.Fatalf("%v %v %+v", err, found, loaded)
	}
	m = fGet(t, h, "GET", "/api/teamroles?project=demo", "")
	if m["found"] != true {
		t.Errorf("%v", m)
	}
	fWrite(t, g.projectDir("demo"), "team.json", "{broken")
	m = fGet(t, h, "GET", "/api/teamroles?project=demo", "")
	if m["ok"] != false || m["hint"] == nil {
		t.Errorf("broken json = hint: %v", m)
	}
}

func fDocsServer(t *testing.T, hits *[]string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hits = append(*hits, r.URL.String())
		if strings.HasSuffix(r.URL.Path, "/search") {
			w.Write([]byte(`{"results":[{"id":"/org/react"}]}`))
			return
		}
		w.Write([]byte("# React docs\nuseState..."))
	}))
}

func TestStreamF8Docslookup(t *testing.T) {
	g, _ := fTestGW(t)
	var hits []string
	srv := fDocsServer(t, &hits)
	defer srv.Close()
	old := docsBase
	docsBase = srv.URL
	defer func() { docsBase = old }()
	ctx := context.Background()
	fixed := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	g.Now = func() time.Time { return fixed }
	// default off
	r := g.DocsLookup(ctx, "react", false)
	if r.OK || r.Hint == "" || len(hits) != 0 {
		t.Fatalf("off by default: %+v hits=%v", r, hits)
	}
	if r := g.DocsLookup(ctx, "re act;rm -rf", false); r.OK || r.Hint == "" || len(hits) != 0 {
		t.Fatalf("bad name: %+v", r)
	}
	g.fSetOptin("docslookup", true)
	r = g.DocsLookup(ctx, "react", false)
	if !r.OK || r.Cached || !strings.Contains(r.Entry.Text, "React docs") || r.Entry.FetchedAt != fixed.Format(time.RFC3339) || r.Entry.Source == "" {
		t.Fatalf("%+v", r)
	}
	// only the library name is sent
	for _, h := range hits {
		if strings.Contains(h, "demo") || strings.Contains(h, g.P.Root) {
			t.Errorf("leak in %s", h)
		}
	}
	n := len(hits)
	r = g.DocsLookup(ctx, "react", false)
	if !r.Cached || len(hits) != n {
		t.Errorf("must serve from cache: %+v", r)
	}
	// cache works even when opted out again and offline
	g.fSetOptin("docslookup", false)
	srv.Close()
	r = g.DocsLookup(ctx, "react", false)
	if !r.OK || !r.Cached {
		t.Errorf("%+v", r)
	}
	// opted in, offline, refresh requested: falls back to the saved copy with a note
	g.fSetOptin("docslookup", true)
	r = g.DocsLookup(ctx, "react", true)
	if !r.OK || !r.Cached || r.Hint == "" {
		t.Errorf("%+v", r)
	}
	// opted in, offline, never cached: neutral hint
	r = g.DocsLookup(ctx, "vue", false)
	if r.OK || r.Hint == "" {
		t.Errorf("%+v", r)
	}
}
