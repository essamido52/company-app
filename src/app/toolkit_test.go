package app

import (
	"encoding/json"
	"net"
	"net/http/httptest"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestToolkitCoreTools(t *testing.T) {
	// subnet: real math, not vibes
	r := runTool("subnet", "192.168.1.0/24", "")
	if r.Err != "" || !strings.Contains(r.Output, "192.168.1.0/24") || !strings.Contains(r.Output, "254") || !strings.Contains(r.Output, "255.255.255.0") {
		t.Fatalf("subnet: %+v", r)
	}
	if r := runTool("subnet", "not-a-cidr", ""); r.Err == "" {
		t.Fatal("bad CIDR must be a clear error")
	}

	// hash identification by length and prefix
	if r := runTool("hashid", "5f4dcc3b5aa765d61d8327deb882cf99", ""); !strings.Contains(r.Output, "MD5") {
		t.Fatalf("32 hex chars must suggest MD5: %+v", r)
	}
	if r := runTool("hashid", "$2y$10$abcdefghijklmnopqrstuv", ""); !strings.Contains(r.Output, "bcrypt") {
		t.Fatalf("%+v", r)
	}

	// decode: base64 and JWT
	if r := runTool("decode", "aGVsbG8=", ""); !strings.Contains(r.Output, "hello") {
		t.Fatalf("base64 decode: %+v", r)
	}
	jwt := "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJtbyJ9.sig"
	if r := runTool("decode", jwt, ""); !strings.Contains(r.Output, `"sub"`) || !strings.Contains(r.Output, "مش تحقق") {
		t.Fatalf("jwt decode must show payload and the no-verification note: %+v", r)
	}

	// IOC extraction
	r = runTool("ioc", "attack from 10.0.0.5 and 10.0.0.5 again, see evil.com, mail bad@guy.org, hash d41d8cd98f00b204e9800998ecf8427e", "")
	for _, want := range []string{"10.0.0.5", "evil.com", "bad@guy.org", "MD5"} {
		if !strings.Contains(r.Output, want) {
			t.Fatalf("ioc missing %s: %s", want, r.Output)
		}
	}
	if strings.Count(r.Output, "10.0.0.5") != 1 { // duplicated in the input, listed once
		t.Fatalf("IOCs must be deduped: %s", r.Output)
	}

	// password: weak and strong, fully offline
	if r := runTool("password", "password123", ""); !strings.Contains(r.Output, "ضعيف") {
		t.Fatalf("common password must be weak: %+v", r)
	}
	if r := runTool("password", "Tr7!kM9#xQ2$vB8&", ""); !strings.Contains(r.Output, "محلي") {
		t.Fatalf("must say it never leaves the machine: %+v", r)
	}

	// regex with the extra param
	if r := runTool("regex", "error at 12:00\nok\nerror at 13:00", `(?i)error`); !strings.Contains(r.Output, "2 match") {
		t.Fatalf("regex: %+v", r)
	}
	if r := runTool("regex", "x", "(["); r.Err == "" {
		t.Fatal("bad pattern must be a clear error")
	}

	// unixtime both directions
	if r := runTool("unixtime", "1733145600", ""); !strings.Contains(r.Output, "2024-12-02") {
		t.Fatalf("unixtime: %+v", r)
	}

	// log summary
	r = runTool("logparse", "INFO start\nERROR fail from 1.2.3.4\nERROR fail from 1.2.3.4\nWARN hmm", "")
	if !strings.Contains(r.Output, "ERROR: 2") || !strings.Contains(r.Output, "1.2.3.4: 2") {
		t.Fatalf("logparse: %s", r.Output)
	}

	// port check on this very machine, a closed port and a live listener
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	r = runTool("ports", "127.0.0.1", itoaForTest(port)+",1")
	if !strings.Contains(r.Output, "مفتوحة") || !strings.Contains(r.Output, itoaForTest(port)) {
		t.Fatalf("open port must be found: %s", r.Output)
	}
	if strings.Contains(r.Output, " 1,") || strings.Contains(r.Output, "[1 ") {
		t.Fatalf("closed port must not appear open: %s", r.Output)
	}
}

func itoaForTest(n int) string { return strconv.Itoa(n) }

func TestLibrarySearchAndContext(t *testing.T) {
	packs, entries := libStats()
	if packs < 4 || entries < 60 {
		t.Fatalf("library too thin: %d packs, %d entries", packs, entries)
	}
	hits := libSearch("XSS في الويب", 5)
	if len(hits) == 0 {
		t.Fatal("XSS must hit CWE-79")
	}
	if hits[0].Key != "CWE-79" {
		t.Fatalf("best XSS hit must be CWE-79, got %s", hits[0].Key)
	}
	hits = libSearch("T1059", 3)
	if len(hits) == 0 || hits[0].Key != "T1059" {
		t.Fatalf("ATT&CK id search must be exact: %+v", hits)
	}
	ctx := libContext("إزاي أتحقق من brute force", 3)
	if ctx == "" || !strings.Contains(ctx, "T1110") {
		t.Fatalf("engine context must carry the ATT&CK fact: %s", ctx)
	}
	if libContext("", 3) != "" {
		t.Fatal("empty query must inject nothing")
	}
}

func TestSkillModulesMatch(t *testing.T) {
	ctx := skillContext("في brute force على السيرفر واللوجات مليانة ERROR")
	if !strings.Contains(ctx, "SOC") {
		t.Fatalf("security question must activate the SOC module: %s", ctx)
	}
	ctx = skillContext("عايز أتعلم subnetting و الـDNS")
	if !strings.Contains(ctx, "شبكات") {
		t.Fatalf("networking question must activate networking: %s", ctx)
	}
	ctx = skillContext("اعمل أداة تحسب hash لملف")
	if !strings.Contains(ctx, "toolkit.go") {
		t.Fatalf("tool requests must get the tool-building scaffold: %s", ctx)
	}
	if skillContext("صباح الخير") != "" {
		t.Fatal("small talk must not load any module")
	}
	// never more than two modules
	ctx = skillContext("thغرة xss في code python على network مع assembly و ai ومسألة leetcode")
	if strings.Count(ctx, "== ") > 2 {
		t.Fatalf("at most two modules: %s", ctx)
	}
	for id := range toolExplain { // every explainer matches a real tool
		found := false
		for _, tl := range toolList {
			if tl.ID == id {
				found = true
			}
		}
		if !found {
			t.Fatalf("explainer %s has no tool", id)
		}
	}
	for _, tl := range toolList { // and every tool has an explainer
		if toolExplain[tl.ID] == "" {
			t.Fatalf("tool %s has no explainer", tl.ID)
		}
	}
}

func TestInstallerRegistry(t *testing.T) {
	if len(installerRegistry) < 10 {
		t.Fatalf("registry too thin: %d", len(installerRegistry))
	}
	for _, e := range installerRegistry {
		if e.License == "" || e.Name == "" {
			t.Fatalf("every entry needs a name and license: %+v", e)
		}
		if len(e.Windows) < 3 || e.Windows[0] != "winget" {
			t.Fatalf("%s needs a real winget command", e.ID)
		}
		if len(e.Linux) != 1 {
			t.Fatalf("%s needs exactly one linux package name", e.ID)
		}
	}
	// on this linux container with no apt, resolution must fail cleanly, not crash
	argv, ok := installerRegistry[0].installArgv()
	if runtime.GOOS == "linux" && linuxPM() == "" && ok {
		t.Fatalf("no package manager means not available: %v", argv)
	}
	if _, err := exec.LookPath("winget"); runtime.GOOS == "windows" && err != nil && ok {
		t.Fatalf("no winget means not available: %v", argv)
	}
}

func TestToolkitAndLibraryEndpoints(t *testing.T) {
	g := testGW(t)
	m := newMuxForOpsTest(g)
	g.registerToolkit(m)
	g.registerInstallers(m)

	rec := httptest.NewRecorder()
	m.ServeHTTP(rec, localReq("POST", "/api/tools/run", strings.NewReader(`{"tool":"hashid","input":"5f4dcc3b5aa765d61d8327deb882cf99"}`)))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "MD5") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}

	rec = httptest.NewRecorder()
	m.ServeHTTP(rec, localReq("GET", "/api/tools/explain?tool=ports", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "بورت") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}

	rec = httptest.NewRecorder()
	m.ServeHTTP(rec, localReq("GET", "/api/library/search?q=SQL+injection", nil))
	var libRes struct {
		Results []libEntry `json:"results"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &libRes); err != nil || len(libRes.Results) == 0 || libRes.Results[0].Key != "CWE-89" {
		t.Fatalf("%s", rec.Body)
	}

	rec = httptest.NewRecorder()
	m.ServeHTTP(rec, localReq("GET", "/api/installers", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Nmap") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}

	rec = httptest.NewRecorder() // unknown tool id must 404, never crash
	m.ServeHTTP(rec, localReq("POST", "/api/installers/run?id=nope", nil))
	if rec.Code != 404 {
		t.Fatalf("%d", rec.Code)
	}
}
