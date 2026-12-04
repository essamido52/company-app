package app

// Stream F5: golint_gate. Inspired by golangci-lint. If golangci-lint is
// installed it runs automatically. Otherwise a native fallback runs: gofmt
// (in-process, go/format), go vet (if go is installed) and our own pattern
// rules. No manual step either way.

import (
	"go/format"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

// golintLineRe reads "path:line:col: message". The path is greedy on purpose: on Windows
// it starts with a drive letter ("C:\x\y.go"), so splitting on the first colon made the
// file name "C" and the real line number disappear.
var golintLineRe = regexp.MustCompile(`^(.+):(\d+):(\d+):\s*(.*)$`)

type LintIssue struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Source string `json:"source"`
	Msg    string `json:"msg"`
}

type LintReport struct {
	Project string      `json:"project,omitempty"`
	Engine  string      `json:"engine"`
	Issues  []LintIssue `json:"issues"`
	Notes   []string    `json:"notes"`
	Pass    bool        `json:"pass"`
}

func LintGateRun(dir string) LintReport {
	rep := LintReport{Issues: []LintIssue{}, Notes: []string{}}
	gofiles := fWalk(dir, map[string]bool{".go": true}, 2<<20)
	if len(gofiles) == 0 {
		rep.Engine = "none"
		rep.Pass = true
		rep.Notes = append(rep.Notes, "مفيش ملفات Go في المشروع، مفيش حاجة تتفحص.")
		return rep
	}
	if out, err, ok := run(dir, 5*time.Minute, "golangci-lint", "run", "--out-format=line-number", "./..."); ok {
		rep.Engine = "golangci-lint"
		for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
			if m := golintLineRe.FindStringSubmatch(l); m != nil && err != nil {
				rep.Issues = append(rep.Issues, LintIssue{File: m[1], Line: atoiDigits(m[2]), Source: "golangci-lint", Msg: strings.TrimSpace(m[4])})
			}
		}
		if err != nil && len(rep.Issues) == 0 {
			rep.Issues = append(rep.Issues, LintIssue{Source: "golangci-lint", Msg: firstLines(out, 5)})
		}
		rep.Pass = len(rep.Issues) == 0
		return rep
	}
	rep.Engine = "native (gofmt + vet + patterns)"
	rep.Notes = append(rep.Notes, "golangci-lint مش منصب، شغلنا البديل native تلقائي.")
	for _, p := range gofiles {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		fm, err := format.Source(b)
		if err != nil {
			rep.Issues = append(rep.Issues, LintIssue{File: fRel(dir, p), Source: "gofmt", Msg: "الملف فيه syntax error: " + firstLines(err.Error(), 1)})
			continue
		}
		if string(fm) != string(b) {
			rep.Issues = append(rep.Issues, LintIssue{File: fRel(dir, p), Source: "gofmt", Msg: "الملف مش متنسق (gofmt)"})
		}
	}
	if hasFile(dir, "go.mod") {
		out, err, ok := run(dir, 3*time.Minute, "go", "vet", "./...")
		if !ok {
			rep.Notes = append(rep.Notes, "go مش منصب، go vet اتخطى.")
		} else if err != nil {
			for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
				if strings.Count(l, ":") >= 2 && !strings.HasPrefix(l, "#") {
					rep.Issues = append(rep.Issues, LintIssue{Source: "go vet", Msg: l})
				}
			}
		}
	} else {
		rep.Notes = append(rep.Notes, "مفيش go.mod، go vet اتخطى.")
	}
	for _, f := range PatScanDir(dir).Findings {
		if strings.HasPrefix(f.Rule, "go-") && f.Severity == "high" {
			rep.Issues = append(rep.Issues, LintIssue{File: f.File, Line: f.Line, Source: "patterns/" + f.Rule, Msg: f.Msg})
		}
	}
	rep.Pass = len(rep.Issues) == 0
	return rep
}

func (g *Gateway) registerGolintGate(mux *http.ServeMux) {
	mux.HandleFunc("/api/lintgate", func(w http.ResponseWriter, r *http.Request) {
		p, dir, ok := g.fProject(w, r)
		if !ok {
			return
		}
		rep := LintGateRun(dir)
		rep.Project = p
		msg := "الفحص عدّى (" + rep.Engine + ")."
		if !rep.Pass {
			msg = "لقينا " + itoa(len(rep.Issues)) + " ملاحظة (" + rep.Engine + ")."
		}
		jsonOut(w, map[string]any{"ok": true, "report": rep, "summary": msg})
	})
}

// atoiDigits reads a run of digits, ignoring anything else.
func atoiDigits(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			continue
		}
		n = n*10 + int(c-'0')
	}
	return n
}
