package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func write(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func gate(rs []GateResult, id string) GateResult {
	for _, r := range rs {
		if r.ID == id {
			return r
		}
	}
	return GateResult{}
}

func TestGatesCatchFakeCode(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.22\n")
	write(t, dir, "main.go", `package main

import "fmt"

func main() { fmt.Println(helper()) }

func helper() int {
	// TODO implement real logic
	return 42
}

func empty() {}

func load() {
	data := mockData
	_ = err
	_ = data
}

var apiKey = "sk-abcdefghijklmnopqrstuvwxyz123456"
var mockData = "fake data"
var name = "lorem ipsum"
`)
	write(t, dir, "tool.py", "def f():\n    pass\n\ntry:\n    x = 1\nexcept:\n    pass\n")
	rs, err := RunGates(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"stubs", "empty-funcs", "placeholders", "silent-errors", "secrets"} {
		g := gate(rs, id)
		if !g.Applicable || g.Passed || len(g.Findings) == 0 {
			t.Errorf("gate %s did not catch: %+v", id, g)
		}
	}
	if g := gate(rs, "tests"); g.Passed {
		t.Errorf("project without tests must not pass the tests gate: %+v", g)
	}
	if g := gate(rs, "mocks"); g.Passed {
		t.Errorf("mocks gate should flag the fake data: %+v", g)
	}
}

func TestGatesPassOnCleanProject(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.22\n")
	write(t, dir, "calc.go", "package x\n\n// Add returns a+b.\nfunc Add(a, b int) int {\n\treturn a + b\n}\n")
	write(t, dir, "calc_test.go", "package x\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(2, 3) != 5 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n")
	rs, _ := RunGates(dir)
	for _, r := range rs {
		if r.Applicable && !r.Passed {
			t.Errorf("clean project failed %s: %+v", r.ID, r.Findings)
		}
	}
	ids := PassedIDs(rs)
	if len(ids) < 7 { // build, stubs, empty-funcs, placeholders, mocks, silent-errors, secrets, tests
		t.Fatalf("passed only %v", ids)
	}
}

func TestBuildGateFailsOnBrokenCode(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.22\n")
	write(t, dir, "a.go", "package x\n\nfunc A() int {\n\treturn \"nope\"\n}\n")
	rs, _ := RunGates(dir)
	if g := gate(rs, "build"); g.Passed || !g.Applicable {
		t.Fatalf("build gate: %+v", g)
	}
}

func TestMocksAllowedInTests(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.22\n")
	write(t, dir, "a_test.go", "package x\n\nvar mockData = 1\n")
	rs, _ := RunGates(dir)
	if g := gate(rs, "mocks"); !g.Passed {
		t.Fatalf("mock in test file flagged: %+v", g)
	}
}

func TestSandboxHostFallbackAndMissingTool(t *testing.T) {
	dir := t.TempDir()
	out, mode, err := SandboxRun(dir, "none", 10*time.Second, "go", "version")
	if err != nil || mode == "none" || out == "" {
		t.Fatalf("%q %s %v", out, mode, err)
	}
	_, mode, err = SandboxRun(dir, "none", 5*time.Second, "definitely-not-a-tool")
	if err == nil || mode != "none" {
		t.Fatalf("missing tool not reported: %s %v", mode, err)
	}
}

func TestSovereignPortedGates(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.js"), []byte("import x from './nope.js'\nconst y = require('fs')\nwhile (true) {\n  x++\n}\nconst latency = Math.random()*100\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "p.html"), []byte("<div onclick=\"go()\">x</div><img src=a.png>\n"), 0o644)
	rs, _ := RunGates(dir)
	bad := map[string]bool{}
	for _, r := range rs {
		if r.Applicable && !r.Passed {
			bad[r.ID] = true
		}
	}
	for _, id := range []string{"loops", "module-mix", "imports", "fake-data", "a11y"} {
		if !bad[id] {
			t.Errorf("gate %s should fail", id)
		}
	}
	d2 := t.TempDir()
	os.WriteFile(filepath.Join(d2, "b.js"), []byte("export function f(){ for(;;){ if (x) break } }\n"), 0o644)
	rs, _ = RunGates(d2)
	for _, r := range rs {
		if r.Applicable && !r.Passed && (r.ID == "loops" || r.ID == "module-mix" || r.ID == "imports") {
			t.Errorf("gate %s false positive: %+v", r.ID, r.Findings)
		}
	}
}

func TestDepsAndCleanCopyGates(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"x","scripts":{"test":"node --test"},"dependencies":{"left-pad":"1.0.0"}}`), 0o644)
	os.WriteFile(filepath.Join(dir, "a.js"), []byte("const l=require('left-pad');const x=require('lodash');const p=require('node:path');const f=require('fs');\n"), 0o644)
	rs, _ := RunGates(dir)
	for _, r := range rs {
		if r.ID == "deps" && (!r.Applicable || r.Passed || len(r.Findings) != 1) {
			t.Errorf("deps gate wrong: %+v", r)
		}
	}
}

func TestPlanMapGate(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "SPEC.md"), []byte("# المشروع\n\n- تسجيل الدخول بالبريد\n- لوحة تحكم تعرض الإحصائيات\n- تقرير الضرائب السنوية\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "login.js"), []byte("// تسجيل الدخول بالبريد\nfunction login(){}\n// لوحة تحكم تعرض الإحصائيات\nfunction dashboard(){}\n"), 0o644)
	files, _ := loadSources(dir)
	r := gatePlanMap(dir, files)
	// z129: مطابقة نص عربي باسم ملف بقت ملاحظة (WARN) مش بوابة، فالحكم للمراجع
	if !r.Applicable || !r.Passed || len(r.Findings) != 0 {
		t.Fatalf("plan-map لازم يعدّي كملاحظة: %+v", r)
	}
	// cover the third item too
	os.WriteFile(filepath.Join(dir, "login.js"), []byte("// تسجيل الدخول بالبريد\nfunction login(){}\n// لوحة تحكم تعرض الإحصائيات\nfunction dashboard(){}\n// تقرير الضرائب السنوية\nfunction taxes(){}\n"), 0o644)
	files, _ = loadSources(dir)
	if r := gatePlanMap(dir, files); !r.Applicable || !r.Passed {
		t.Fatalf("plan-map should pass: %+v", r)
	}
	if r := gatePlanMap(t.TempDir(), nil); r.Applicable {
		t.Fatal("plan-map without SPEC.md must be not applicable")
	}
}

func TestBootGate(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("ENV-SKIP: node not installed")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"x","main":"srv.js","scripts":{"start":"node srv.js"}}`), 0o644)
	os.WriteFile(filepath.Join(dir, "srv.js"), []byte("const http=require('http');http.createServer((q,s)=>{s.end('ok')}).listen(process.env.PORT,'127.0.0.1');\n"), 0o644)
	files, _ := loadSources(dir)
	if r := gateBoot(dir, files); !r.Applicable || !r.Passed {
		t.Fatalf("boot should pass: %+v", r)
	}
	// a server that crashes on start must fail
	os.WriteFile(filepath.Join(dir, "srv.js"), []byte("throw new Error('boom');\n"), 0o644)
	if r := gateBoot(dir, files); !r.Applicable || r.Passed {
		t.Fatalf("boot should fail: %+v", r)
	}
}

func TestVulnGateNotApplicable(t *testing.T) {
	if r := gateVuln(t.TempDir(), nil); r.Applicable {
		t.Fatal("vuln without lockfile must be not applicable")
	}
}

func TestPerfAndIntegrationGates(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("ENV-SKIP: node not installed")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"x","main":"srv.js","scripts":{"test":"node --test"}}`), 0o644)
	os.WriteFile(filepath.Join(dir, "srv.js"), []byte("const http=require('http');\nconst srv=http.createServer((q,s)=>{s.end('ok')});\nsrv.listen(0);\nsrv.unref();\nmodule.exports=srv;\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "srv.test.js"), []byte("const test=require('node:test');\nconst srv=require('./srv.js');\ntest('hits the server',async()=>{const a=srv.address().address();});\n"), 0o644)
	files, _ := loadSources(dir)
	if r := gatePerf(dir, files); !r.Applicable || !r.Passed {
		t.Fatalf("perf should pass: %+v", r)
	}
	// no test hits the server over HTTP: integration must fail
	if r := gateIntegration(dir, files); !r.Applicable || r.Passed {
		t.Fatalf("integration should fail without an http hit: %+v", r)
	}
	os.WriteFile(filepath.Join(dir, "srv.test.js"), []byte("const test=require('node:test');\nconst http=require('http');\nconst srv=require('./srv.js');\ntest('hits the server',async()=>{await new Promise((res,rej)=>{http.get('http://127.0.0.1:1',res).on('error',()=>res())});});\n"), 0o644)
	files, _ = loadSources(dir)
	if r := gateIntegration(dir, files); !r.Applicable || !r.Passed {
		t.Fatalf("integration should pass: %+v", r)
	}
	// no server: not applicable
	dir2 := t.TempDir()
	os.WriteFile(filepath.Join(dir2, "a.js"), []byte("module.exports=1;\n"), 0o644)
	files2, _ := loadSources(dir2)
	if r := gateIntegration(dir2, files2); r.Applicable {
		t.Fatal("integration without a server must be not applicable")
	}
}

// TestGateCountMatchesRegistry locks the number the UI shows to the gates that really run.
func TestGateCountMatchesRegistry(t *testing.T) {
	rs, err := RunGates(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != GateCount() {
		t.Fatalf("GateCount %d but RunGates ran %d", GateCount(), len(rs))
	}
	if GateCount() < 20 {
		t.Fatalf("the 20 required gates must all be present, got %d", GateCount())
	}
}
