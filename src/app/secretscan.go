package app

// Stream F2: secretscan. Inspired by gitleaks. Known key formats plus a high
// entropy check on project files, with obvious test values ignored. Results are
// grouped per file and the secret itself is always masked in the output.

import (
	"math"
	"net/http"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type ssRule struct {
	ID, Name string
	Re       *regexp.Regexp
}

var ssRules = []ssRule{
	{"aws-access-key", "AWS access key", regexp.MustCompile(`\b(AKIA|ASIA)[0-9A-Z]{16}\b`)},
	{"github-token", "GitHub token", regexp.MustCompile(`\b(ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{36,}\b`)},
	{"github-pat", "GitHub fine-grained token", regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{22,}\b`)},
	{"google-api-key", "Google API key", regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{35}\b`)},
	{"slack-token", "Slack token", regexp.MustCompile(`\bxox[abprs]-[0-9A-Za-z\-]{10,}\b`)},
	{"stripe-live", "Stripe live key", regexp.MustCompile(`\b[sr]k_live_[0-9A-Za-z]{16,}\b`)},
	{"openai-key", "OpenAI style key", regexp.MustCompile(`\bsk-(proj-)?[A-Za-z0-9_\-]{32,}\b`)},
	{"groq-key", "Groq key", regexp.MustCompile(`\bgsk_[A-Za-z0-9]{30,}\b`)},
	{"openrouter-key", "OpenRouter key", regexp.MustCompile(`\bsk-or-v1-[0-9a-f]{40,}\b`)},
	{"private-key", "Private key block", regexp.MustCompile(`-----BEGIN (RSA |EC |DSA |OPENSSH |PGP )?PRIVATE KEY( BLOCK)?-----`)},
	{"jwt", "JWT", regexp.MustCompile(`\beyJ[A-Za-z0-9_\-]{10,}\.eyJ[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{10,}\b`)},
}

// generic assignment: name = "value" where the name smells like a secret.
var ssAssign = regexp.MustCompile(`(?i)(secret|token|passw(or)?d|api[_-]?key|auth|credential|private[_-]?key)\w*["']?\s*[:=]+\s*["']([^"'\s]{20,})["']`)

// ssFake marks a sample value, never a sample line. Matching the whole line meant a real
// key sitting on a line that mentioned "test" or "example" was dropped, and skipping test
// files outright hid exactly the keys that get committed by accident. It is applied to the
// matched value only.
var ssFake = regexp.MustCompile(`(?i)(example|dummy|changeme|placeholder|your[_-]?(api|key|token|secret)|x{6,}|fake|sample|notasecret|<[^>]+>|\$\{|\{\{|redacted|\*{4,}|0{8,}|1234567890|abcdef|insert)`)

// ssFakeValue is ssFake plus the plain test markers, which are only ever ignored when they
// are the value itself.
var ssFakeValue = regexp.MustCompile(`(?i)^(test|testing|todo|secret|password|token|key|value|none|null|nil|empty)$`)

type SecretHit struct {
	Rule    string  `json:"rule"`
	Name    string  `json:"name"`
	Line    int     `json:"line"`
	Masked  string  `json:"masked"`
	Entropy float64 `json:"entropy,omitempty"`
}

type SecretFile struct {
	File string      `json:"file"`
	Hits []SecretHit `json:"hits"`
}

type SecretReport struct {
	Project string       `json:"project,omitempty"`
	Scanned int          `json:"scanned"`
	Ignored int          `json:"ignored_test_values"`
	Files   []SecretFile `json:"files"`
	Total   int          `json:"total"`
	Notes   []string     `json:"notes"`
}

func ssEntropy(s string) float64 {
	if s == "" {
		return 0
	}
	cnt := map[rune]int{}
	n := 0
	for _, r := range s {
		cnt[r]++
		n++
	}
	h := 0.0
	for _, c := range cnt {
		p := float64(c) / float64(n)
		h -= p * math.Log2(p)
	}
	return h
}

func ssMask(s string) string {
	if len(s) <= 8 {
		return strings.Repeat("*", len(s))
	}
	return s[:4] + strings.Repeat("*", 6) + "(" + itoa(len(s)) + " حرف)"
}

// ssScanLines returns hits and how many obvious sample values were ignored. There is no
// test-file exemption: a key is a key wherever it sits.
func ssScanLines(lines []string) ([]SecretHit, int) {
	var hits []SecretHit
	ign := 0
	for i, ln := range lines {
		if len(ln) > 4000 || strings.Contains(ln, "gitleaks:allow") {
			continue
		}
		matched := false
		for _, r := range ssRules {
			m := r.Re.FindString(ln)
			if m == "" {
				continue
			}
			if ssFake.MatchString(m) || ssFakeValue.MatchString(m) {
				ign++
				matched = true
				continue
			}
			hits = append(hits, SecretHit{Rule: r.ID, Name: r.Name, Line: i + 1, Masked: ssMask(m)})
			matched = true
		}
		if matched {
			continue
		}
		if m := ssAssign.FindStringSubmatch(ln); m != nil {
			v := m[len(m)-1]
			e := ssEntropy(v)
			if e < 3.8 {
				continue
			}
			if ssFake.MatchString(v) || ssFakeValue.MatchString(v) || strings.ContainsAny(v, "()[]") || strings.HasPrefix(v, "http") || strings.Contains(v, "/") && strings.Count(v, "/") > 2 {
				ign++
				continue
			}
			hits = append(hits, SecretHit{Rule: "high-entropy", Name: "قيمة عشوائية عالية الـ entropy", Line: i + 1, Masked: ssMask(v), Entropy: math.Round(e*100) / 100})
		}
	}
	return hits, ign
}

var ssSkipExt = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".ico": true, ".zip": true, ".gz": true, ".exe": true, ".dll": true, ".woff": true, ".woff2": true, ".ttf": true, ".pdf": true, ".sum": true, ".lock": true, ".db": true, ".sqlite": true}

func SecretScanDir(dir string) SecretReport {
	rep := SecretReport{Files: []SecretFile{}, Notes: []string{}}
	for _, p := range fWalk(dir, nil, 1<<20) {
		if ssSkipExt[strings.ToLower(filepath.Ext(p))] {
			continue
		}
		rel := fRel(dir, p)
		lines := patReadLines(p)
		if len(lines) == 0 {
			continue
		}
		bin := false
		for _, l := range lines[:min(len(lines), 5)] {
			if strings.ContainsRune(l, 0) {
				bin = true
			}
		}
		if bin {
			continue
		}
		rep.Scanned++
		hits, ign := ssScanLines(lines)
		rep.Ignored += ign
		if len(hits) > 0 {
			rep.Files = append(rep.Files, SecretFile{File: rel, Hits: hits})
			rep.Total += len(hits)
		}
	}
	sort.Slice(rep.Files, func(i, j int) bool { return rep.Files[i].File < rep.Files[j].File })
	if rep.Scanned == 0 {
		rep.Notes = append(rep.Notes, "مفيش ملفات في المشروع لسه.")
	}
	if _, _, ok := run(dir, 5*time.Second, "gitleaks", "version"); ok {
		rep.Notes = append(rep.Notes, "gitleaks منصب، بس الفحص هنا native ومش بيعتمد عليه.")
	}
	return rep
}

func (g *Gateway) registerSecretscan(mux *http.ServeMux) {
	mux.HandleFunc("/api/secretscan", func(w http.ResponseWriter, r *http.Request) {
		p, dir, ok := g.fProject(w, r)
		if !ok {
			return
		}
		rep := SecretScanDir(dir)
		rep.Project = p
		msg := "فحصنا " + itoa(rep.Scanned) + " ملف ومفيش أسرار ظاهرة."
		if rep.Total > 0 {
			msg = "لقينا " + itoa(rep.Total) + " سر محتمل في " + itoa(len(rep.Files)) + " ملف. اتمسحوا من الناتج (masked). غيّر المفاتيح دي."
		}
		jsonOut(w, map[string]any{"ok": true, "report": rep, "summary": msg})
	})
}
