package app

// Static analysis for benchmark submissions: formatting, security, design and
// requirement-match are measured by real static checks on the submitted code,
// never by asking a model to judge itself. Syntax correctness is measured by
// actually running the tests (a syntax error crashes the run).

import (
	"regexp"
	"strings"
)

// BenchDims holds the per-dimension scores (each 0..1) Mo asked for.
type BenchDims struct {
	FirstTry float64 `json:"first_try"` // solved fully on the first attempt
	Speed    float64 `json:"speed"`     // measured model response latency
	Output   float64 `json:"output"`    // hidden tests pass ratio (real execution)
	Code     float64 `json:"code"`      // runs cleanly, no crash, no stubs
	Design   float64 `json:"design"`    // static heuristics: function length, nesting, duplication
	Format   float64 `json:"format"`    // static checks: whitespace, brackets, leftovers
	Security float64 `json:"security"`  // static vulnerability count
	ReqMatch float64 `json:"req_match"` // required files and exports actually delivered
}

func (d BenchDims) plus(o BenchDims) BenchDims {
	return BenchDims{d.FirstTry + o.FirstTry, d.Speed + o.Speed, d.Output + o.Output, d.Code + o.Code, d.Design + o.Design, d.Format + o.Format, d.Security + o.Security, d.ReqMatch + o.ReqMatch}
}

func (d BenchDims) div(n float64) BenchDims {
	if n <= 0 {
		return d
	}
	return BenchDims{d.FirstTry / n, d.Speed / n, d.Output / n, d.Code / n, d.Design / n, d.Format / n, d.Security / n, d.ReqMatch / n}
}

// composite is the weighted strength score over the 8 dimensions.
func (d BenchDims) composite() float64 {
	s := 0.22*d.FirstTry + 0.20*d.Output + 0.14*d.Code + 0.12*d.ReqMatch + 0.12*d.Security + 0.08*d.Speed + 0.06*d.Design + 0.06*d.Format
	if s < 0 {
		return 0
	}
	if s > 1 {
		return 1
	}
	return s
}

var (
	trailWSRe   = regexp.MustCompile(`[ \t]+$`)
	todoRe      = regexp.MustCompile(`(?i)\b(TODO|FIXME|XXX|HACK)\b`)
	consoleRe   = regexp.MustCompile(`\bconsole\.(log|debug|info)\(`)
	stubThrowRe = regexp.MustCompile(`not implemented|NotImplementedError`)
	secRe       = regexp.MustCompile(`eval\(|new Function|child_process|innerHTML\s*=|document\.write\(|process\.env`)
	secretRe    = regexp.MustCompile(`(?i)(api[_-]?key|secret|password|token)\s*[:=]\s*["'][A-Za-z0-9_\-]{12,}["']`)
	exportUseRe = func(name string) *regexp.Regexp {
		return regexp.MustCompile(`\b(function\s+` + regexp.QuoteMeta(name) + `|` + regexp.QuoteMeta(name) + `\s*=|module\.exports)`)
	}
)

// analyzeCode runs the static checks over the model's submitted files.
// reqOK/reqTotal count delivered required files and exports.
func analyzeCode(files map[string]string, tk benchTask2) (format, security, stubs, reqOK, reqTotal int, design float64) {
	totalLines, longLines, trailLines, mixedIndent, consoleN, todoN := 0, 0, 0, 0, 0, 0
	funcLens, curLen, maxNest := []int{}, 0, 0
	lineSeen := map[string]int{}
	dupLines := 0
	for _, f := range files {
		for _, ln := range strings.Split(f, "\n") {
			totalLines++
			if trailWSRe.MatchString(ln) {
				trailLines++
			}
			if len(ln) > 120 {
				longLines++
			}
			trim := strings.TrimLeft(ln, " \t")
			ind := ln[:len(ln)-len(trim)]
			if strings.Contains(ind, " ") && strings.Contains(ind, "\t") {
				mixedIndent++
			}
			nest := 0
			for _, c := range ind {
				if c == ' ' {
					nest++
				} else if c == '\t' {
					nest += 2
				}
			}
			if nest/4 > maxNest {
				maxNest = nest / 4
			}
			if strings.HasPrefix(trim, "function ") || strings.HasPrefix(trim, "const ") && strings.Contains(trim, "=>") {
				if curLen > 0 {
					funcLens = append(funcLens, curLen)
				}
				curLen = 1
			} else if curLen > 0 {
				curLen++
				if trim == "}" {
					funcLens = append(funcLens, curLen)
					curLen = 0
				}
			}
			key := strings.TrimSpace(ln)
			if len(key) > 12 && !strings.HasPrefix(key, "//") {
				lineSeen[key]++
				if lineSeen[key] == 2 {
					dupLines++
				}
			}
			consoleN += len(consoleRe.FindAllString(ln, -1))
			todoN += len(todoRe.FindAllString(ln, -1))
		}
		security += len(secRe.FindAllString(f, -1)) + len(secretRe.FindAllString(f, -1))
		stubs += len(stubThrowRe.FindAllString(f, -1))
	}
	if curLen > 0 {
		funcLens = append(funcLens, curLen)
	}
	// formatting: issues normalized per 100 lines so big files are not unfairly punished
	issues := trailLines + longLines + mixedIndent + consoleN + todoN
	format = issues
	_ = totalLines
	// design: long functions, deep nesting, duplication
	longFns := 0
	for _, l := range funcLens {
		if l > 60 {
			longFns++
		}
	}
	design = 1.0
	if len(funcLens) > 0 {
		design -= 0.2 * float64(longFns) / float64(len(funcLens))
	}
	if maxNest > 4 {
		design -= 0.15 * float64(maxNest-4)
	}
	if totalLines > 0 {
		design -= 0.5 * float64(dupLines) / float64(totalLines)
	}
	if design < 0 {
		design = 0
	}
	// requirement match: required files exist, required exports appear
	for _, p := range tk.ReqFiles {
		reqTotal++
		if _, ok := files[p]; ok {
			reqOK++
		}
	}
	for _, name := range tk.ReqExport {
		reqTotal++
		for _, f := range files {
			if exportUseRe(name).MatchString(f) {
				reqOK++
				break
			}
		}
	}
	return
}

// formatScore converts a raw formatting issue count into 0..1 (per 100 lines).
func formatScore(issues, totalLines int) float64 {
	if totalLines <= 0 {
		return 0.5
	}
	per100 := float64(issues) * 100 / float64(totalLines)
	s := 1 - per100/25 // 25 issues per 100 lines = 0
	if s < 0 {
		return 0
	}
	return s
}

// secScore: any real vulnerability pattern is heavy; 3 or more means zero.
func secScore(issues int) float64 {
	s := 1 - 0.34*float64(issues)
	if s < 0 {
		return 0
	}
	return s
}

// speedScore maps average model response latency to 0..1 (30s average = 0.5).
func speedScore(avgMS float64) float64 {
	if avgMS <= 0 {
		return 0.5
	}
	return 1 / (1 + avgMS/30000)
}

// solveScore: fewer attempts is better; attempt 1 = 1.0 down to attempt 8 = 0.3.
func solveScore(attempt int, solved bool, passRatio float64) float64 {
	if solved {
		s := 1.1 - 0.1*float64(attempt)
		if s < 0.3 {
			s = 0.3
		}
		return s
	}
	if passRatio > 0 {
		return 0.4 * passRatio
	}
	return 0
}
