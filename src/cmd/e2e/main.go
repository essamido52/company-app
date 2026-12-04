// Command e2e starts the real built binary and checks the running app end to end.
// It needs no API key and burns no quota: every model call goes to the local
// fake provider (package fakeprovider), which speaks the OpenRouter API shape.
//
//	go build -o zaynox ./cmd/zaynox && go run ./cmd/e2e -bin ./zaynox -out e2e-results.json
//
// Each check prints "E2E <id> PASS|FAIL <detail>". Exit code is 1 if any check fails.
package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"companyapp/fakeprovider"
)

type result struct {
	ID     string `json:"id"`
	Pass   bool   `json:"pass"`
	Detail string `json:"detail"`
}

var (
	results []result
	fake    *fakeprovider.Server
	fakeURL string
	bin     string
	home    string
	base    string
	port    string
	proc    *exec.Cmd
)

func report(id string, ok bool, f string, a ...any) {
	d := fmt.Sprintf(f, a...)
	st := "PASS"
	if !ok {
		st = "FAIL"
	}
	fmt.Printf("E2E %s %s %s\n", id, st, d)
	results = append(results, result{id, ok, d})
}

func freePort() string {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l.Close()
	_, p, _ := net.SplitHostPort(l.Addr().String())
	return p
}

func start() {
	proc = exec.Command(bin)
	proc.Env = append(os.Environ(), "COMPANYAPP_HOME="+home, "COMPANYAPP_PORT="+port, "COMPANYAPP_NOBROWSER=1")
	logf, _ := os.OpenFile(filepath.Join(home, "e2e-app.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	proc.Stdout, proc.Stderr = logf, logf
	if err := proc.Start(); err != nil {
		fmt.Println("cannot start app:", err)
		os.Exit(2)
	}
}

func waitUp() bool {
	for i := 0; i < 100; i++ {
		if c, _, _ := get("/api/version"); c == 200 {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

func kill() {
	if proc != nil && proc.Process != nil {
		proc.Process.Kill()
		proc.Wait()
	}
}

var hc = &http.Client{Timeout: 60 * time.Second}

func do(method, path string, body any, hdr map[string]string) (int, []byte, http.Header) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, base+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		if strings.EqualFold(k, "Host") {
			req.Host = v
		} else {
			req.Header.Set(k, v)
		}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, []byte(err.Error()), nil
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b, resp.Header
}

func get(path string) (int, []byte, http.Header) { return do("GET", path, nil, nil) }
func post(path string, body any) (int, map[string]any) {
	c, b, _ := do("POST", path, body, nil)
	var m map[string]any
	json.Unmarshal(b, &m)
	return c, m
}
func getJSON(path string) map[string]any {
	_, b, _ := get(path)
	var m map[string]any
	json.Unmarshal(b, &m)
	return m
}

func fakeCfg(f func(*fakeprovider.Config)) { fake.SetConfig(f) }

func pollState(project string, secs int, want ...string) (string, map[string]any) {
	var last map[string]any
	for i := 0; i < secs*5; i++ {
		last = getJSON("/api/run/state?project=" + project)
		st, _ := last["state"].(map[string]any)
		s, _ := st["status"].(string)
		for _, w := range want {
			if s == w {
				return s, last
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	st, _ := last["state"].(map[string]any)
	s, _ := st["status"].(string)
	return s, last
}

func newProject(name string) bool {
	post("/api/projects/create", map[string]string{"Name": name})
	post("/api/chat/send", map[string]string{"Project": name, "Text": "عايز آلة حاسبة"})
	post("/api/spec/generate", map[string]string{"Project": name})
	post("/api/spec/approve", map[string]string{"Project": name})
	_, pg := post("/api/plan/generate", map[string]string{"Project": name})
	added, _ := pg["added"].(float64)
	return added >= 2
}

func events(project string) []map[string]any {
	_, b, _ := get("/api/run/events?project=" + project + "&after=0")
	var ev []map[string]any
	json.Unmarshal(b, &ev)
	return ev
}

func addAccount(label, key string) (int, map[string]any) {
	return post("/api/account/add", map[string]any{"provider": "custom", "label": label, "key": key, "extra": map[string]string{"base_url": fakeURL + "/v1"}})
}

func main() {
	flag.StringVar(&bin, "bin", "", "path to the built binary")
	out := flag.String("out", "e2e-results.json", "results file")
	phase := flag.String("phase", "all", "all | A (burst check only) | B (everything else)")
	flag.Parse()
	if bin == "" {
		fmt.Println("usage: e2e -bin <binary>")
		os.Exit(2)
	}
	abs, _ := filepath.Abs(bin)
	bin = abs

	fake = fakeprovider.New()
	fs := httptest.NewServer(fake.Handler())
	defer fs.Close()
	fakeURL = fs.URL

	// Phase A, pristine home, nothing seeded: adding one account must not make the
	// app fire a burst of requests on its own (that burns a free daily limit).
	if *phase == "all" || *phase == "A" {
		phaseA()
	}
	if *phase == "A" {
		finish(*out)
	}

	// Phase B: the app's own benchmark would grade the fake's canned answers as
	// weak and (correctly) refuse to build with them, so the home starts with
	// measured results already on disk, exactly like an app that has run before.
	home, _ = os.MkdirTemp("", "e2e-home-")
	defer os.RemoveAll(home)
	seedBench(home)
	port = freePort()
	base = "http://127.0.0.1:" + port
	start()
	defer kill()

	// E01 launch and UI load
	up := waitUp()
	report("E01-launch", up, "app answers /api/version on %s (%s/%s)", port, runtime.GOOS, runtime.GOARCH)
	if !up {
		finish(*out)
	}
	c, b, h := get("/")
	report("E02-ui-loads", c == 200 && strings.Contains(h.Get("Content-Type"), "text/html") && len(b) > 5000 && strings.Contains(string(b), "<html"), "GET / -> %d, %d bytes, %s", c, len(b), h.Get("Content-Type"))
	c, b, _ = get("/api/status")
	report("E03-status", c == 200 && strings.Contains(string(b), "providers"), "GET /api/status -> %d", c)

	// E04 add accounts: a bad key is refused at add time and nothing is saved; a good one
	// discovers models with the same request
	c, _ = addAccount("bad", "bad")
	st := getJSON("/api/status")
	saved := 0
	if accs, _ := st["accounts"].([]any); len(accs) > 0 {
		saved = len(accs)
	}
	report("E04-bad-key-refused-at-add", c == 400 && saved == 0, "bad key add -> %d, saved accounts=%d", c, saved)
	for _, a := range getJSON("/api/status")["accounts"].([]any) {
		post("/api/account/delete?id="+a.(map[string]any)["ID"].(string), nil)
	}
	fake.Reset()
	c, _ = addAccount("good-A", "KEY-A")
	st = getJSON("/api/status")
	mc := 0.0
	for _, p := range st["providers"].([]any) {
		if pm := p.(map[string]any); pm["id"] == "custom" {
			mc, _ = pm["ModelCount"].(float64)
		}
	}
	report("E05-model-discovery", c == 200 && mc >= 10, "account add -> %d, custom provider shows %.0f models (fake serves %d)", c, mc, len(fakeprovider.DefaultModels()))
	c, b, _ = get("/v1/models")
	report("E06-gateway-lists-models", c == 200 && strings.Contains(string(b), "deepseek"), "GET /v1/models -> %d", c)

	// E07 a plain and a streamed completion through the gateway, usage counted
	before := fake.Stats().Chat
	c, b, _ = do("POST", "/v1/chat/completions", map[string]any{"model": "auto", "messages": []map[string]string{{"role": "user", "content": "hi"}}}, nil)
	okPlain := c == 200 && strings.Contains(string(b), "choices")
	c2, b2, _ := do("POST", "/v1/chat/completions", map[string]any{"model": "auto", "stream": true, "messages": []map[string]string{{"role": "user", "content": "hi"}}}, nil)
	okStream := c2 == 200 && strings.Contains(string(b2), "data: [DONE]")
	report("E07-completion-plain-and-stream", okPlain && okStream && fake.Stats().Chat >= before+2 && fake.Stats().Streamed >= 1, "plain=%d stream=%d fake saw %d calls, %d streamed", c, c2, fake.Stats().Chat-before, fake.Stats().Streamed)
	us := getJSON("/api/usage/today")
	pp, _ := us["per_provider"].(map[string]any)
	usTot, _ := us["total"].(float64)
	report("E08-usage-counted", usTot >= 2 && len(pp) >= 1, "usage today total=%.0f per_provider=%v", usTot, pp)

	// E09 full run to its end state
	// the app benchmarks a new account by itself; give that burst a moment so the run is measured alone
	time.Sleep(2 * time.Second)
	planned := newProject("p1")
	fake.Reset()
	addedAgain := false
	_ = addedAgain
	c, _ = post("/api/run/start", map[string]string{"Project": "p1"})
	status, rs := pollState("p1", 90, "done", "blocked")
	acc, _ := rs["accepted"].(float64)
	tot, _ := rs["total"].(float64)
	files := getJSON("/api/run/files?project=p1")
	_ = files
	_, fb, _ := get("/api/run/files?project=p1")
	report("E09-full-run-to-done", planned && status == "done" && acc == tot && tot >= 2 && strings.Contains(string(fb), "calc.go"), "plan ok=%v start=%d status=%s accepted=%.0f/%.0f files=%s", planned, c, status, acc, tot, strings.TrimSpace(string(fb)))
	sawReview := false
	for _, e := range events("p1") {
		if e["kind"] == "review" {
			sawReview = true
		}
	}
	report("E10-run-has-independent-review", sawReview && fake.Stats().ByRole["review"] >= 2, "review events=%v, reviewer calls=%d", sawReview, fake.Stats().ByRole["review"])
	// E11 live preview really serves the project's own index.html
	os.WriteFile(filepath.Join(home, "projects", "p1", "index.html"), []byte("<h1>preview-marker</h1>"), 0o644)
	c, b, _ = get("/preview/p1/")
	report("E11-live-preview-route", c == 200 && strings.Contains(string(b), "preview-marker"), "GET /preview/p1/ -> %d (serves the project index.html)", c)

	// E12 ladder: forced failures escalate, the run still ends done
	fake.Reset()
	fakeCfg(func(c *fakeprovider.Config) { c.FailCodeN = 2; c.FailMode = "test" })
	newProject("p2")
	fake.SetConfig(func(c *fakeprovider.Config) { c.FailCodeN = 2; c.FailMode = "test" })
	post("/api/run/start", map[string]string{"Project": "p2"})
	status, rs = pollState("p2", 120, "done", "blocked")
	models := fake.Stats().LastModels
	var codeModels []string
	_ = codeModels
	distinct := map[string]bool{}
	for _, mm := range models {
		distinct[mm] = true
	}
	retries := 0
	for _, e := range events("p2") {
		if e["kind"] == "error" || e["kind"] == "gate" {
			retries++
		}
	}
	escal := 0
	for _, e := range events("p2") {
		if strings.Contains(fmt.Sprint(e["text"]), "تصعيد") {
			escal++
		}
	}
	report("E12-ladder-escalates-on-forced-failure", status == "done" && fake.Stats().CodeCalls >= 3 && escal >= 1, "status=%s code calls=%d escalation events=%d distinct models=%d error/gate events=%d", status, fake.Stats().CodeCalls, escal, len(distinct), retries)

	// E13 per-account limit: A is rate limited, B takes over
	fake.Reset()
	addAccount("good-B", "KEY-B")
	fakeCfg(func(c *fakeprovider.Config) { c.LimitKeyAfter = map[string]int{"KEY-A": 0}; c.RetryAfter = 120 })
	// the custom provider is opt-in for rotation; enable rotation for the test through the app's own endpoint
	post("/api/provider/rotate?id=custom", nil)
	c, b, h = do("POST", "/v1/chat/completions", map[string]any{"model": "auto", "messages": []map[string]string{{"role": "user", "content": "hi"}}}, nil)
	report("E13-account-limit-switches-account", c == 200 && h.Get("X-Gateway-Account") == "good-B", "status=%d served by account %q (A limited, B ok)", c, h.Get("X-Gateway-Account"))

	// E14 everything limited: honest stop (503), never a silent weak model; run waits then resumes
	fake.Reset()
	fakeCfg(func(c *fakeprovider.Config) {
		c.LimitKeyAfter = map[string]int{"KEY-A": 0, "KEY-B": 0}
		c.RetryAfter = 5
	})
	for i := 0; i < 3; i++ {
		do("POST", "/v1/chat/completions", map[string]any{"model": "auto", "messages": []map[string]string{{"role": "user", "content": "hi"}}}, nil)
	}
	c, b, h = do("POST", "/v1/chat/completions", map[string]any{"model": "auto", "messages": []map[string]string{{"role": "user", "content": "hi"}}}, nil)
	report("E14-all-limited-stops-honestly", c == 503 && h.Get("Retry-After") != "" && strings.Contains(string(b), "الشغل واقف"), "status=%d retry-after=%q", c, h.Get("Retry-After"))

	// E15 bad key (401) is not shown as a limit that will renew. The checks above
	// put every account into cooldown on purpose, so clear it first: otherwise the
	// request never reaches the provider and the answer is about the old cooldowns.
	post("/api/cooldown/clear", nil)
	fake.Reset()
	fakeCfg(func(c *fakeprovider.Config) { c.GoodKeys = []string{"nobody"} })
	c, b, _ = do("POST", "/v1/chat/completions", map[string]any{"model": "auto", "messages": []map[string]string{{"role": "user", "content": "hi"}}}, nil)
	report("E15-401-not-reported-as-limit", c >= 400 && !strings.Contains(string(b), "هيكمل"), "status=%d body=%s", c, trunc(string(b)))
	fake.Reset()

	post("/api/cooldown/clear", nil)
	// E16 Arabic search over saved chats (hamza folding and a prefix)
	_, cs := post("/api/chat2/create", nil)
	id, _ := cs["id"].(string)
	sc, sr := post("/api/chat2/send", map[string]any{"ID": id, "Text": "المسؤول عن النظام بيراجع تسجيل الدخول والمؤسسة"})
	_, _ = sc, sr
	s1 := getJSON("/api/search/chat?q=" + "مسوول")
	s2 := getJSON("/api/search/chat?q=" + "مؤسسه")
	n1, _ := s1["count"].(float64)
	n2, _ := s2["count"].(float64)
	report("E16-arabic-search-folds-hamza-and-taa", id != "" && n1 >= 1 && n2 >= 1, "chat id=%q, 'مسوول' -> %.0f hit, 'مؤسسه' -> %.0f hit", id, n1, n2)

	// E17 PDF export and text extraction of the exported PDF
	c, pdfb, _ := do("POST", "/api/export/pdf", map[string]string{"Project": "p1"}, nil)
	// project folders only: the export comes back in the HTTP response (the product never
	// writes it to a path the user picks), and doctext reads it from a project folder.
	pdfDir := filepath.Join(home, "projects", "pdfcheck")
	os.MkdirAll(pdfDir, 0o755)
	pdfPath := filepath.Join(pdfDir, "exported.pdf")
	os.WriteFile(pdfPath, pdfb, 0o644)
	c2, tb, _ := get("/api/doctext?path=" + url.QueryEscape(pdfPath))
	// the same file outside every project folder must be refused
	outPath := filepath.Join(home, "exported-outside.pdf")
	os.WriteFile(outPath, pdfb, 0o644)
	_, ob, _ := get("/api/doctext?path=" + url.QueryEscape(outPath))
	var od map[string]any
	json.Unmarshal(ob, &od)
	outRefused := od["ok"] != true
	var dt map[string]any
	json.Unmarshal(tb, &dt)
	txt, _ := dt["text"].(string)
	arabic := false
	for _, r := range txt {
		if r >= 0x0600 && r <= 0x06FF {
			arabic = true
		}
	}
	report("E17-pdf-export-and-extraction", c == 200 && bytes.HasPrefix(pdfb, []byte("%PDF")) && c2 == 200 && dt["ok"] == true && arabic && outRefused, "export %d (%d bytes), doctext in a project folder ok=%v chars=%v arabic letters present=%v, same file outside the project refused=%v", c, len(pdfb), dt["ok"], dt["chars"], arabic, outRefused)

	// E18 conflict check: a file edited outside during a run is not overwritten
	fake.Reset()
	newProject("p3")
	pdir := filepath.Join(home, "projects", "p3")
	os.MkdirAll(pdir, 0o755)
	os.WriteFile(filepath.Join(pdir, "calc.go"), []byte("package x\n\n// mine v1\nfunc Add(a, b int) int { return a + b }\n"), 0o644)
	fakeCfg(func(c *fakeprovider.Config) { c.HangSeconds = 3 })
	post("/api/run/start", map[string]string{"Project": "p3"})
	time.Sleep(1200 * time.Millisecond)
	os.WriteFile(filepath.Join(pdir, "calc.go"), []byte("package x\n\n// EDITED BY THE USER WHILE THE RUN WAS WORKING\nfunc Add(a, b int) int { return a + b }\n"), 0o644)
	fakeCfg(func(c *fakeprovider.Config) { c.HangSeconds = 0 })
	pollState("p3", 60, "done", "blocked")
	kept, _ := os.ReadFile(filepath.Join(pdir, "calc.go"))
	conflictEv := false
	for _, e := range events("p3") {
		if strings.Contains(fmt.Sprint(e["text"]), "تعارض") || strings.Contains(fmt.Sprint(e["text"]), "اتغيّر") || strings.Contains(fmt.Sprint(e["text"]), "اتعدل") {
			conflictEv = true
		}
	}
	report("E18-conflict-check-keeps-external-edit", strings.Contains(string(kept), "EDITED BY THE USER"), "user's edit survived=%v, conflict event seen=%v", strings.Contains(string(kept), "EDITED BY THE USER"), conflictEv)

	// E19 zip import: normal files in, secrets and traversal out
	var zb bytes.Buffer
	zw := zip.NewWriter(&zb)
	for name, body := range map[string]string{"app/main.go": "package main\n", "README.md": "hi", ".env": "SECRET=1", "id_ecdsa": "KEY", "../../escape.txt": "x"} {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	c, _ = post("/api/projects/import-zip", map[string]any{"project": "zipped", "content_base64": base64.StdEncoding.EncodeToString(zb.Bytes())})
	_, e1 := os.Stat(filepath.Join(home, "projects", "zipped", "app", "main.go"))
	_, e2 := os.Stat(filepath.Join(home, "projects", "zipped", ".env"))
	_, e3 := os.Stat(filepath.Join(home, "projects", "escape.txt"))
	_, e4 := os.Stat(filepath.Join(home, "escape.txt"))
	report("E19-zip-import-safe", c == 200 && e1 == nil && e2 != nil && e3 != nil && e4 != nil, "import -> %d, main.go in=%v, .env skipped=%v, traversal blocked=%v", c, e1 == nil, e2 != nil, e3 != nil && e4 != nil)
	_, e5 := os.Stat(filepath.Join(home, "projects", "zipped", "id_ecdsa"))
	report("E20-zip-import-skips-all-secret-files", e5 != nil, "id_ecdsa skipped=%v", e5 != nil)

	// E21 host and origin guard on the whole app, /v1 included
	c, _, _ = do("GET", "/api/status", nil, map[string]string{"Host": "evil.example"})
	c1, _, _ := do("GET", "/api/status", nil, map[string]string{"Origin": "https://evil.example"})
	report("E21-guard-api", c == 403 && c1 == 403, "foreign Host -> %d, foreign Origin -> %d", c, c1)
	cv, _, _ := do("POST", "/v1/chat/completions", map[string]any{"model": "auto", "messages": []map[string]string{{"role": "user", "content": "x"}}}, map[string]string{"Host": "evil.example", "Origin": "https://evil.example"})
	report("E22-guard-v1", cv == 403, "foreign Host+Origin on /v1/chat/completions -> %d", cv)

	// E24 restart mid-run: accepted work is kept, the next start does only what is left
	fake.Reset()
	newProject("p4")
	post("/api/run/start", map[string]string{"Project": "p4"})
	for i := 0; i < 150; i++ {
		rs = getJSON("/api/run/state?project=p4")
		if a, _ := rs["accepted"].(float64); a >= 1 {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	accBefore, _ := rs["accepted"].(float64)
	fakeCfg(func(c *fakeprovider.Config) { c.HangSeconds = 60 })
	time.Sleep(1500 * time.Millisecond)
	kill() // the process dies in the middle of an item
	codeAtKill := fake.Stats().ByRole["code"]
	fakeCfg(func(c *fakeprovider.Config) { c.HangSeconds = 0 })
	start()
	back := waitUp()
	rs = getJSON("/api/run/state?project=p4")
	accAfterRestart, _ := rs["accepted"].(float64)
	// nobody presses Start: the run that was live when the process died continues by itself
	status, rs = pollState("p4", 90, "done", "blocked")
	_, resumedByItself := rs["resumed_note"]
	accEnd, _ := rs["accepted"].(float64)
	redone := fake.Stats().ByRole["code"] - codeAtKill
	report("E24-restart-mid-run-resumes-without-redoing", back && accBefore >= 1 && accAfterRestart >= accBefore && status == "done" && redone <= 2 && resumedByItself, "accepted before kill=%.0f, after restart=%.0f, end=%.0f status=%s code calls after restart=%d, continued without Start=%v (items still open: %.0f)", accBefore, accAfterRestart, accEnd, status, redone, resumedByItself, 2-accBefore)

	// E25 the app stops cleanly: nothing listens after the process is gone
	kill()
	time.Sleep(500 * time.Millisecond)
	c, _, _ = get("/api/version")
	report("E25-process-exit-frees-port", c == 0, "after kill, GET -> %d (0 = refused)", c)

	finish(*out)
}

func seedBench(h string) {
	os.MkdirAll(filepath.Join(h, "data"), 0o755)
	rows := map[string]map[string]any{}
	for i, m := range fakeprovider.DefaultModels() {
		rows[m] = map[string]any{"passed": 10 - i/2, "total": 10, "score": 0.95 - 0.05*float64(i), "tries": 1, "tasks": "seeded", "when": time.Now().Format("2006-01-02 15:04"), "level": 1}
	}
	b, _ := json.Marshal(rows)
	os.WriteFile(filepath.Join(h, "data", "bench.json"), b, 0o644)
}

func phaseA() {
	h, _ := os.MkdirTemp("", "e2e-homeA-")
	defer os.RemoveAll(h)
	home = h
	port = freePort()
	base = "http://127.0.0.1:" + port
	start()
	if !waitUp() {
		report("E23-add-account-does-not-burn-quota", false, "app did not start in phase A")
		kill()
		return
	}
	addAccount("good-A", "KEY-A")
	time.Sleep(25 * time.Second)
	burst := fake.Stats().Chat
	report("E23-add-account-does-not-burn-quota", burst <= 5, "chat requests the fake saw in 25s after adding one account and sending nothing: %d", burst)
	kill()
	fake.Reset()
}

func trunc(s string) string {
	if len(s) > 120 {
		return s[:120]
	}
	return s
}

func finish(out string) {
	b, _ := json.MarshalIndent(map[string]any{"os": runtime.GOOS, "results": results}, "", " ")
	os.WriteFile(out, b, 0o644)
	failed := 0
	for _, r := range results {
		if !r.Pass {
			failed++
		}
	}
	fmt.Printf("E2E SUMMARY %d checks, %d failed, os=%s\n", len(results), failed, runtime.GOOS)
	kill()
	if failed > 0 {
		os.Exit(1)
	}
	os.Exit(0)
}
