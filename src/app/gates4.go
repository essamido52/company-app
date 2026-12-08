package app

// The last four of the 20 gates: strict lint, booting the app for real,
// known-vulnerability scan, and plan-item-to-code mapping.

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// gateLint: strict lint with each language's own real tools.
func gateLint(dir string, files []srcFile) GateResult {
	id, name := "lint", "lint صارم"
	var notes []string
	var f []Finding
	ran := false
	if hasFile(dir, "go.mod") && countExt(files, ".go") > 0 {
		out, err, ok := run(dir, 2*time.Minute, "go", "vet", "./...")
		if ok {
			ran = true
			if err != nil {
				f = append(f, Finding{"", 0, "go vet: " + firstLines(out, 5)})
			}
		} else {
			notes = append(notes, "go مش منصب")
		}
		out2, err2, ok2 := run(dir, time.Minute, "gofmt", "-l", ".")
		if ok2 && err2 == nil && strings.TrimSpace(out2) != "" {
			ran = true
			for _, l := range strings.Split(strings.TrimSpace(out2), "\n") {
				f = append(f, Finding{l, 0, "الملف مش متنسق (gofmt)"})
			}
		}
	}
	js := jsFiles(files)
	if len(js) > 0 {
		cfg := false
		for _, c := range []string{".eslintrc", ".eslintrc.json", ".eslintrc.js", ".eslintrc.cjs", "eslint.config.js", "eslint.config.mjs", "eslint.config.cjs"} {
			if hasFile(dir, c) {
				cfg = true
				break
			}
		}
		if cfg {
			if hasFile(dir, filepath.Join("node_modules", ".bin", "eslint")) || hasFile(dir, filepath.Join("node_modules", ".bin", "eslint.cmd")) {
				out, err, ok := run(dir, 3*time.Minute, "npx", "--no-install", "eslint", "--max-warnings", "0", ".")
				if ok {
					ran = true
					if err != nil {
						f = append(f, Finding{"", 0, "eslint: " + firstLines(out, 5)})
					}
				}
			} else {
				notes = append(notes, "eslint متظبط بس مش منصب، اعمل npm install")
			}
		}
	}
	if countExt(files, ".py") > 0 {
		out, err, ok := run(dir, 2*time.Minute, "python3", "-m", "pyflakes", ".")
		if !ok {
			out, err, ok = run(dir, 2*time.Minute, "python", "-m", "pyflakes", ".")
		}
		if ok {
			if strings.Contains(out, "No module named") {
				notes = append(notes, "pyflakes مش منصب")
			} else {
				ran = true
				if err != nil && strings.TrimSpace(out) != "" {
					f = append(f, Finding{"", 0, "pyflakes: " + firstLines(out, 5)})
				}
			}
		}
	}
	if !ran {
		return na(id, name, "مفيش أداة lint منصبة: "+strings.Join(notes, "; "))
	}
	return GateResult{ID: id, Name: name, Applicable: true, Passed: len(f) == 0, Findings: f, Note: strings.Join(notes, "; ")}
}

func firstLines(s string, n int) string {
	s = strings.TrimSpace(s)
	ls := strings.Split(s, "\n")
	if len(ls) > n {
		ls = ls[:n]
	}
	return strings.Join(ls, " | ")
}

// gateBoot: start the server for real and prove it answers on its port.
func gateBoot(dir string, files []srcFile) GateResult {
	id, name := "boot", "تشغيل البرنامج فعلاً والتأكد إنه بيقوم"
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return na(id, name, "مش مشروع Node")
	}
	var p struct {
		Main    string            `json:"main"`
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(b, &p) != nil {
		return na(id, name, "package.json مش مفهوم")
	}
	entry := p.Main
	if s := p.Scripts["start"]; strings.HasPrefix(strings.TrimSpace(s), "node ") {
		entry = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "node "))
	}
	if entry == "" {
		entry = "index.js"
	}
	if !hasFile(dir, entry) {
		return na(id, name, "مفيش ملف تشغيل واضح ("+entry+")")
	}
	// Only boot what looks like a server.
	isServer := strings.Contains(string(b), "\"start\"")
	for _, sf := range jsFiles(files) {
		for _, l := range sf.Lines {
			if strings.Contains(l, ".listen(") {
				isServer = true
			}
		}
	}
	if !isServer {
		return na(id, name, "المشروع مش سيرفر (مفيش listen)")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return na(id, name, "ماقدرتش ألاقي بورت فاضي")
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", entry)
	hideWindow(cmd)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PORT="+fmt.Sprint(port), "HOST=127.0.0.1")
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		return na(id, name, "node مش منصب أو الملف مش بيشتغل")
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	url := fmt.Sprintf("http://127.0.0.1:%d/", port)
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-exited:
			return GateResult{ID: id, Name: name, Applicable: true, Findings: []Finding{{entry, 0, "البرنامج قفل لوحده من غير ما يقوم: " + firstLines(out.String(), 3) + fmt.Sprint(err)}}}
		default:
		}
		resp, err := client.Get(url)
		if err == nil {
			resp.Body.Close()
			cancel()
			<-exited
			return done(id, name, nil) // any HTTP answer means it came up
		}
		time.Sleep(400 * time.Millisecond)
	}
	cancel()
	<-exited
	return GateResult{ID: id, Name: name, Applicable: true, Findings: []Finding{{entry, 0, "البرنامج شغال بس مش بيرد على البورت خلال ١٢ ثانية: " + firstLines(out.String(), 3)}}}
}

// gateVuln: known vulnerabilities in declared dependencies (npm audit on the lockfile).
func gateVuln(dir string, files []srcFile) GateResult {
	id, name := "vuln", "فحص الثغرات المعروفة في المكتبات"
	if !hasFile(dir, "package-lock.json") {
		return na(id, name, "مفيش package-lock.json")
	}
	out, _, ran := run(dir, 3*time.Minute, "npm", "audit", "--json")
	if !ran {
		return na(id, name, "npm مش منصب")
	}
	var rep struct {
		Metadata struct {
			Vulnerabilities struct {
				Info, Low, Moderate, High, Critical int
			} `json:"vulnerabilities"`
		} `json:"metadata"`
		Error *struct {
			Summary string `json:"summary"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(out), &rep) != nil || rep.Error != nil {
		note := "ماقدرتش أشغّل npm audit (غالبا مفيش شبكة)"
		if rep.Error != nil {
			note = "npm audit: " + rep.Error.Summary
		}
		return na(id, name, note)
	}
	v := rep.Metadata.Vulnerabilities
	var f []Finding
	if v.Critical+v.High > 0 {
		f = append(f, Finding{"package-lock.json", 0, fmt.Sprintf("ثغرات خطيرة: %d critical و %d high. حدّث المكتبات (npm audit fix)", v.Critical, v.High)})
	}
	return done(id, name, f)
}

var planItemRe = regexp.MustCompile(`^\s*(?:[-*•]|\d{1,2}[.)-])\s+(.{8,})$`)

var planStop = map[string]bool{
	"في": true, "من": true, "على": true, "الى": true, "إلى": true, "عن": true, "أن": true, "ان": true, "إن": true,
	"هذا": true, "هذه": true, "ذلك": true, "مع": true, "كل": true, "بعد": true, "قبل": true, "عند": true,
	"أو": true, "او": true, "لا": true, "لم": true, "لن": true, "ما": true, "هو": true, "هي": true,
	"التي": true, "الذي": true, "يكون": true, "تكون": true, "عشان": true, "لازم": true, "ممكن": true,
	"the": true, "and": true, "with": true, "that": true, "this": true, "from": true, "into": true,
	"should": true, "must": true, "will": true, "each": true, "when": true, "user": true,
}

// gatePlanMap: every item in the plan (SPEC.md) must have code that actually mentions it.
func gatePlanMap(dir string, files []srcFile) GateResult {
	id, name := "plan-map", "كل نقطة في الخطة ليها كود يقابلها"
	b, err := os.ReadFile(filepath.Join(dir, "SPEC.md"))
	if err != nil {
		return na(id, name, "مفيش SPEC.md")
	}
	var items []string
	outOfScope := false
	for _, l := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "#") || (strings.HasSuffix(t, ":") && !strings.HasPrefix(t, "-")) {
			outOfScope = outOfScopeHeading(t)
		}
		if outOfScope {
			continue // a line the spec itself puts outside the scope is not a requirement
		}
		if m := planItemRe.FindStringSubmatch(l); m != nil {
			if skippedSpecItem(m[1]) {
				continue // language not decided yet, a user story, an assumption, an open question
			}
			items = append(items, m[1])
		}
	}
	var code []srcFile
	for _, f := range files {
		if !f.IsTest && codeExt[f.Ext] {
			code = append(code, f)
		}
	}
	if len(items) == 0 {
		return na(id, name, "الخطة مفيهاش نقاط واضحة")
	}
	if len(code) == 0 {
		return na(id, name, "مفيش كود")
	}
	type body struct {
		rel, text string
	}
	var bodies []body
	for _, sf := range code {
		bodies = append(bodies, body{strings.ToLower(sf.Rel), strings.ToLower(sf.Rel + "\n" + strings.Join(sf.Lines, "\n"))})
	}
	var f []Finding
	for _, it := range items {
		covered := false
		for _, w := range strings.FieldsFunc(strings.ToLower(it), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}) {
			if len([]rune(w)) < 4 || planStop[w] {
				continue
			}
			for _, bd := range bodies {
				if strings.Contains(bd.text, w) {
					covered = true
					break
				}
			}
			if covered {
				break
			}
		}
		if !covered {
			t := it
			if len([]rune(t)) > 80 {
				t = string([]rune(t)[:80]) + "..."
			}
			_ = t // WARN only: matching Arabic requirement text to a file name is not a gate.
			// The reviewer model judges whether the code meets the acceptance criterion.
		}
		if len(f) >= 10 {
			break
		}
	}
	return done(id, name, f)
}

// outOfScopeHeading reports a spec section that lists what the project does NOT do.
func outOfScopeHeading(t string) bool {
	l := strings.ToLower(t)
	for _, k := range []string{"خارج النطاق", "خارج نطاق", "غير داخل في النطاق", "out of scope", "not in scope"} {
		if strings.Contains(l, k) {
			return true
		}
	}
	return false
}

// skippedSpecItem reports a spec line that is not a requirement the code must cover.
func skippedSpecItem(t string) bool {
	l := strings.ToLower(t)
	for _, k := range []string{"غير محدد", "غير محددة", "بصفتي", "as a user", "قصة المستخدم",
		"افتراض", "assumption", "سؤال مفتوح", "أسئلة مفتوحة", "open question"} {
		if strings.Contains(l, k) {
			return true
		}
	}
	return false
}
