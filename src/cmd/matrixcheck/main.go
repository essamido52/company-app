// Command matrixcheck turns docs/requirements.tsv into docs/REQUIREMENTS-MATRIX.md and
// fails (exit 1) if any counted requirement is uncovered, any referenced test is
// missing, did not run, was skipped or failed, or any test failed at all.
//
//	go run ./cmd/matrixcheck -gojson go-test.json -e2e e2e-results.json[,other.json] -out ../docs/REQUIREMENTS-MATRIX.md
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type req struct {
	ID, Kind, Area, Text, Tests, Strength, Note string
	Status                                      string
	Why                                         []string
}

// skips that are expected: one needs a child process, one needs the unwrapped mux.
var allowedSkips = map[string]bool{"TestMCPFakeServer": true, "TestFeaturesCatalogPathsExist": true}

// evidenceFile is a committed result produced out of band (for example a real-model run
// that needs a key CI cannot hold). It is accepted only when it names the requirement,
// carries a commit and a strength, and every case passed.
type evidenceFile struct {
	Requirement string `json:"requirement"`
	Strength    string `json:"strength"`
	Commit      string `json:"commit"`
	Date        string `json:"date"`
	ExitCode    int    `json:"exit_code"`
	Cases       []struct {
		Pass bool `json:"pass"`
	} `json:"cases"`
}

// loadEvidence checks a committed evidence file for requirement id and returns its strength.
func loadEvidence(path, id string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("cannot read evidence %s", path)
	}
	var e evidenceFile
	if json.Unmarshal(b, &e) != nil {
		return "", fmt.Errorf("evidence %s is not valid json", path)
	}
	switch {
	case e.Requirement != id:
		return "", fmt.Errorf("evidence %s is for %q, not %s", path, e.Requirement, id)
	case strings.TrimSpace(e.Commit) == "" || strings.TrimSpace(e.Date) == "":
		return "", fmt.Errorf("evidence %s has no commit or date", path)
	case e.Strength != "real" && e.Strength != "weak":
		return "", fmt.Errorf("evidence %s strength must be real or weak", path)
	case len(e.Cases) == 0:
		return "", fmt.Errorf("evidence %s has no cases", path)
	case e.ExitCode != 0:
		return "", fmt.Errorf("evidence %s records exit code %d", path, e.ExitCode)
	}
	for i, c := range e.Cases {
		if !c.Pass {
			return "", fmt.Errorf("evidence %s case %d did not pass", path, i+1)
		}
	}
	return e.Strength, nil
}

// strengths that mean "approved, deferred, not built". Each has its own matrix label.
var deferredLabels = map[string]string{
	"deferred-backlog": "DEFERRED (approved backlog, not built)",
	"deferred-design":  "DEFERRED (approved design, not built)",
}

// declined is its own state: the user decided the item is not happening. It is never
// deferred (there is nothing to build later) and never uncovered (nothing is missing).
var declinedLabels = map[string]string{
	"declined": "DECLINED (the user's decision)",
}

func main() {
	tsv := flag.String("tsv", "../docs/requirements.tsv", "requirements table")
	gojson := flag.String("gojson", "", "go test -json output")
	e2e := flag.String("e2e", "", "comma separated e2e result files (one per OS)")
	out := flag.String("out", "../docs/REQUIREMENTS-MATRIX.md", "markdown output")
	appdir := flag.String("app", "app", "directory with the Go tests")
	flag.Parse()

	// 1. requirements
	var reqs []*req
	f, err := os.Open(*tsv)
	if err != nil {
		fmt.Println("cannot read", *tsv, err)
		os.Exit(2)
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		ln := sc.Text()
		if strings.HasPrefix(ln, "#") || strings.TrimSpace(ln) == "" {
			continue
		}
		c := strings.Split(ln, "\t")
		for len(c) < 7 {
			c = append(c, "")
		}
		reqs = append(reqs, &req{ID: c[0], Kind: c[1], Area: c[2], Text: c[3], Tests: c[4], Strength: c[5], Note: c[6]})
	}
	f.Close()

	// 2. which test functions exist
	exists := map[string]bool{}
	files, _ := filepath.Glob(filepath.Join(*appdir, "*_test.go"))
	// tool packages are tested too (the release zip writer, the native transition proof):
	// their results are in the same go-test.json, so their names must resolve as well
	cmdfiles, _ := filepath.Glob(filepath.Join(filepath.Dir(*appdir), "cmd", "*", "*_test.go"))
	files = append(files, cmdfiles...)
	re := regexp.MustCompile(`(?m)^func (Test\w+)\(`)
	for _, p := range files {
		b, _ := os.ReadFile(p)
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			exists[m[1]] = true
		}
	}

	// 3. go test results
	goRes := map[string]string{}
	failedTests := 0
	unexpectedSkips := []string{}
	envSkips := []string{}
	skipText := map[string]string{}
	if *gojson != "" {
		gf, err := os.Open(*gojson)
		if err != nil {
			fmt.Println("cannot read", *gojson)
			os.Exit(2)
		}
		s2 := bufio.NewScanner(gf)
		s2.Buffer(make([]byte, 1<<22), 1<<22)
		for s2.Scan() {
			var e struct{ Action, Test, Output string }
			if json.Unmarshal(s2.Bytes(), &e) != nil || e.Test == "" || strings.Contains(e.Test, "/") {
				continue
			}
			// نص التخطي بيتجمع عشان نعرف سببه: تخطي موسوم ENV-SKIP معناه «البيئة دي
			// مافيهاش الحاجة» وده متوقع، وتخطي من غير الوسم يفضل غير متوقع ويفشل الشجرة.
			if e.Action == "output" && e.Output != "" && len(skipText[e.Test]) < 4000 {
				skipText[e.Test] += e.Output
			}
			switch e.Action {
			case "pass", "fail", "skip":
				goRes[e.Test] = e.Action
				if e.Action == "fail" {
					failedTests++
				}
				if e.Action == "skip" && !allowedSkips[e.Test] {
					if strings.Contains(skipText[e.Test], "ENV-SKIP") {
						envSkips = append(envSkips, e.Test)
					} else {
						unexpectedSkips = append(unexpectedSkips, e.Test)
					}
				}
			}
		}
		gf.Close()
	}

	// 4. e2e results, per OS
	e2eRes := map[string]map[string]bool{} // id -> os -> pass
	e2eOS := []string{}
	for _, p := range strings.Split(*e2e, ",") {
		if strings.TrimSpace(p) == "" {
			continue
		}
		b, err := os.ReadFile(strings.TrimSpace(p))
		if err != nil {
			fmt.Println("cannot read e2e results", p)
			os.Exit(2)
		}
		var r struct {
			OS      string
			Results []struct {
				ID   string
				Pass bool
			}
		}
		json.Unmarshal(b, &r)
		if !contains(e2eOS, r.OS) {
			e2eOS = append(e2eOS, r.OS)
		}
		for _, x := range r.Results {
			if e2eRes[x.ID] == nil {
				e2eRes[x.ID] = map[string]bool{}
			}
			e2eRes[x.ID][r.OS] = x.Pass
		}
	}

	// 5. judge
	counted, covered, deferred, declined := 0, 0, 0, 0
	for _, r := range reqs {
		if r.Kind == "unclear" {
			r.Status = "UNCLEAR"
			continue
		}
		// principle: a standing rule the user stated that is not one behaviour a test can
		// assert (e.g. "nothing needs several manual steps"). Excluded by name, never
		// counted as uncovered and never silently dropped.
		if r.Kind == "principle" {
			r.Status = "PRINCIPLE (excluded by name)"
			continue
		}
		counted++
		// deferred: approved by the user for a later phase, not built. Not uncovered, never
		// hidden: it is counted apart and printed with its reason.
		if label, ok := deferredLabels[r.Strength]; ok {
			r.Status = label
			deferred++
			continue
		}
		if label, ok := declinedLabels[r.Strength]; ok {
			r.Status = label
			declined++
			continue
		}
		byEvidence := false
		evStrength := ""
		for _, t := range strings.Split(r.Tests, ";") {
			if t = strings.TrimSpace(t); strings.HasPrefix(t, "evidence:") {
				byEvidence = true
				st, err := loadEvidence(filepath.Join(filepath.Dir(*tsv), "evidence", strings.TrimPrefix(t, "evidence:")), r.ID)
				if err != nil {
					r.Why = append(r.Why, err.Error())
					evStrength = "invalid"
				} else if evStrength != "invalid" {
					evStrength = st
				}
			}
		}
		if byEvidence {
			r.Strength = evStrength // the strength the evidence file records
		}
		if r.Strength != "real" || strings.TrimSpace(r.Tests) == "" || r.Tests == "-" {
			r.Status = "UNCOVERED"
			if r.Strength == "weak" {
				r.Status = "UNCOVERED (weak test)"
			}
			continue
		}
		ok := true
		for _, t := range strings.Split(r.Tests, ";") {
			t = strings.TrimSpace(t)
			switch {
			case strings.HasPrefix(t, "go:"):
				n := strings.TrimPrefix(t, "go:")
				if !exists[n] {
					ok = false
					r.Why = append(r.Why, "missing test "+n)
				} else if goRes[n] != "pass" {
					ok = false
					r.Why = append(r.Why, n+" result="+orNone(goRes[n]))
				}
			case strings.HasPrefix(t, "evidence:"):
				// already validated above
			case strings.HasPrefix(t, "e2e:"):
				id := strings.TrimPrefix(t, "e2e:")
				m := e2eRes[id]
				if len(m) == 0 {
					ok = false
					r.Why = append(r.Why, "e2e "+id+" has no result")
					continue
				}
				for _, o := range e2eOS {
					if !m[o] {
						ok = false
						r.Why = append(r.Why, "e2e "+id+" failed or missing on "+o)
					}
				}
			default:
				ok = false
				r.Why = append(r.Why, "bad reference "+t)
			}
		}
		if ok {
			r.Status = "COVERED"
			if byEvidence {
				r.Status = "COVERED (by committed evidence, not a CI result)"
			}
			covered++
		} else {
			r.Status = "UNCOVERED (test missing/failing)"
		}
	}

	// 6. routes
	routes := scanRoutes(*appdir)
	var testText strings.Builder
	for _, p := range files {
		b, _ := os.ReadFile(p)
		testText.Write(b)
	}
	if b, err := os.ReadFile("cmd/e2e/main.go"); err == nil {
		testText.Write(b)
	}
	tt := testText.String()
	mentioned := 0
	for _, rt := range routes {
		if strings.Contains(tt, rt) {
			mentioned++
		}
	}

	// 7. write markdown
	notBuilt := deferred + declined
	pct := 0.0
	if counted-notBuilt > 0 {
		pct = 100 * float64(covered) / float64(counted-notBuilt)
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "# Requirement to test matrix\n\n")
	fmt.Fprintf(&sb, "**Summary: %d requirements, %d covered, %d not built (deferred %d, declined %d), %d uncovered, %.1f%% of the rows that are neither deferred nor declined covered.**  Unclear (not counted): %d.  Principle (excluded by name): %d.\n\n", counted, covered, notBuilt, deferred, declined, counted-notBuilt-covered, pct, countKind(reqs, "unclear"), countKind(reqs, "principle"))
	fmt.Fprintf(&sb, "Whole go test run: %d tests with a result, %d failed, %d unexpected skips, %d environment skips (tagged ENV-SKIP). e2e OS runs: %s.\n\n", len(goRes), failedTests, len(unexpectedSkips), len(envSkips), strings.Join(e2eOS, ", "))
	fmt.Fprintf(&sb, "Rules: COVERED needs every listed test to exist, run and pass, and the test must drive the real code path. A stub-only or partial test is listed as UNCOVERED (weak test).\n\n")
	for _, k := range []string{"agreed", "scope", "redteam", "principle", "unclear"} {
		fmt.Fprintf(&sb, "## %s\n\n| id | area | requirement | status | tests | note |\n|---|---|---|---|---|---|\n", k)
		for _, r := range reqs {
			if r.Kind != k {
				continue
			}
			t := strings.ReplaceAll(r.Tests, ";", "<br>")
			note := r.Note
			if len(r.Why) > 0 {
				note += " | " + strings.Join(r.Why, "; ")
			}
			fmt.Fprintf(&sb, "| %s | %s | %s | %s | %s | %s |\n", r.ID, r.Area, r.Text, r.Status, t, strings.ReplaceAll(note, "|", "/"))
		}
		sb.WriteString("\n")
	}
	if deferred > 0 {
		fmt.Fprintf(&sb, "## Deferred (approved, not built, not covered)\n\nThese rows are not counted as uncovered, and none of them is covered either. Each stays here with its reason.\n\n| id | requirement | status | reason |\n|---|---|---|---|\n")
		for _, r := range reqs {
			if _, ok := deferredLabels[r.Strength]; ok && r.Kind != "unclear" && r.Kind != "principle" {
				fmt.Fprintf(&sb, "| %s | %s | %s | %s |\n", r.ID, r.Text, r.Status, strings.ReplaceAll(r.Note, "|", "/"))
			}
		}
		sb.WriteString("\n")
	}
	if declined > 0 {
		fmt.Fprintf(&sb, "## Declined (the user's decision, not built, not missing)\n\nThe user cancelled these. They are not deferred, not covered and not uncovered: nothing here is missing, and nothing is proposed again.\n\n| id | requirement | status | reason |\n|---|---|---|---|\n")
		for _, r := range reqs {
			if _, ok := declinedLabels[r.Strength]; ok && r.Kind != "unclear" && r.Kind != "principle" {
				fmt.Fprintf(&sb, "| %s | %s | %s | %s |\n", r.ID, r.Text, r.Status, strings.ReplaceAll(r.Note, "|", "/"))
			}
		}
		sb.WriteString("\n")
	}
	fmt.Fprintf(&sb, "## Routes\n\n%d routes are registered in the source. %d of them appear by name in a test file or the e2e runner. This is a reference count only: a route that is mentioned is not proved correct.\n\n", len(routes), mentioned)
	sb.WriteString("| route | named in a test |\n|---|---|\n")
	for _, rt := range routes {
		fmt.Fprintf(&sb, "| %s | %v |\n", rt, strings.Contains(tt, rt))
	}
	os.MkdirAll(filepath.Dir(*out), 0o755)
	os.WriteFile(*out, []byte(sb.String()), 0o644)

	fmt.Printf("MATRIX: %d requirements, %d covered, %d not built (deferred %d, declined %d), %d uncovered, %.1f%% of non-deferred-and-non-declined (unclear %d, principle %d, go tests failed %d, unexpected skips %d, env skips %d)\n", counted, covered, notBuilt, deferred, declined, counted-notBuilt-covered, pct, countKind(reqs, "unclear"), countKind(reqs, "principle"), failedTests, len(unexpectedSkips), len(envSkips))
	bad := false
	for _, r := range reqs {
		if _, ok := deferredLabels[r.Strength]; ok && r.Kind != "unclear" && r.Kind != "principle" {
			fmt.Printf("  DEFERRED %s %s | %s\n", r.ID, r.Status, r.Note)
		}
	}
	for _, r := range reqs {
		if _, ok := declinedLabels[r.Strength]; ok && r.Kind != "unclear" && r.Kind != "principle" {
			fmt.Printf("  DECLINED %s %s | %s\n", r.ID, r.Status, r.Note)
		}
	}
	for _, r := range reqs {
		_, def := deferredLabels[r.Strength]
		_, dec := declinedLabels[r.Strength]
		if r.Kind != "unclear" && r.Kind != "principle" && !def && !dec && !strings.HasPrefix(r.Status, "COVERED") {
			fmt.Printf("  UNCOVERED %s %s %s\n", r.ID, r.Status, strings.Join(r.Why, "; "))
			bad = true
		}
	}
	for _, s := range envSkips {
		fmt.Printf("  ENV-SKIP %s (tagged ENV-SKIP: the environment lacks what this test needs)\n", s)
	}
	for _, s := range unexpectedSkips {
		fmt.Println("  UNEXPECTED SKIP", s)
		bad = true
	}
	if failedTests > 0 {
		fmt.Println("  go tests failed:", failedTests)
		bad = true
	}
	if *gojson == "" {
		fmt.Println("  no go test results given")
		bad = true
	}
	if bad {
		os.Exit(1)
	}
}

func contains(a []string, s string) bool {
	for _, x := range a {
		if x == s {
			return true
		}
	}
	return false
}

func orNone(s string) string {
	if s == "" {
		return "not run"
	}
	return s
}

func countKind(rs []*req, k string) int {
	n := 0
	for _, r := range rs {
		if r.Kind == k {
			n++
		}
	}
	return n
}

var routeRe = regexp.MustCompile(`(?:regAPI\(mux, |HandleFunc\()"(/[^"]*)"`)

func scanRoutes(dir string) []string {
	seen := map[string]bool{}
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	for _, p := range files {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(p)
		for _, m := range routeRe.FindAllStringSubmatch(string(b), -1) {
			seen[m[1]] = true
		}
	}
	var out []string
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
