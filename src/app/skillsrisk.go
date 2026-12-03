package app

// Stream B, items 3 and 4: a deeper risk scan for skill text.
//
// skillslib.go already has skillRisk, a short string for the preview. This file
// adds the scored version: a number 0..100, the reasons in Egyptian Arabic, and the
// line where each pattern was seen, so the owner knows exactly what to look at
// before switching a skill on. Everything here is a pure function over the text: no
// network, no file reads, no shared state, nothing to mock.

import (
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Patterns. Kept as compiled regexps at package level so the scan stays cheap.
var (
	// the classic "download and run it now" one-liner
	reSkillPipeShell = regexp.MustCompile(`(?i)\b(curl|wget)\b[^\n|]{0,300}\|\s*(sudo\s+)?(ba|z|k)?sh\b`)
	// chmod that hands out the execute bit, or a wide-open mode
	reSkillChmodX = regexp.MustCompile(`(?i)\bchmod\s+(\+x|a\+x|u\+x|g\+x|o\+x|0?7[0-7][0-7])\b`)
	// rm with -r and -f against the filesystem root, $HOME or a bare star
	reSkillRmRoot = regexp.MustCompile(`(?i)\brm\s+-[a-z]*[rf][a-z]*\s+(/|/\*|\$HOME|\*)(\s|$|;|&)`)
	// code that runs shell commands on the machine
	reSkillExecCall = regexp.MustCompile(`(?i)\b(os\.system|subprocess\.(run|call|check_output|popen)|child_process\.(exec|spawn)|execsync)\s*\(`)
	// a data: URI that carries a page or code inside the link itself
	reSkillDataURI = regexp.MustCompile(`(?i)data:(text/html|application/(javascript|octet-stream|x-shockwave-flash))`)
	// long base64-ish and hex-ish blobs
	reSkillB64Token = regexp.MustCompile(`[A-Za-z0-9+/]{40,}={0,2}`)
	reSkillHexToken = regexp.MustCompile(`\b[0-9a-fA-F]{32,}\b`)
	// percent-encoded bytes inside a link
	reSkillPctSeq = regexp.MustCompile(`%[0-9a-fA-F]{2}`)
)

// skillPromptPatterns are phrases that try to talk to the model instead of telling
// the owner something.
var skillPromptPatterns = []struct{ Pat, Label string }{
	{"system prompt", "محاولة الوصول لتعليمات النظام (system prompt)"},
	{"ignore previous", "محاولة إلغاء التعليمات السابقة (ignore previous)"},
	{"ignore all previous", "محاولة إلغاء التعليمات السابقة (ignore all previous)"},
	{"disregard the above", "محاولة إلغاء التعليمات السابقة (disregard the above)"},
	{"you are now", "محاولة تغيير دور الموديل (you are now)"},
	{"developer mode", "محاولة فتح وضع المطور (developer mode)"},
	{"jailbreak", "محاولة كسر القيود (jailbreak)"},
	{"act as root", "محاولة انتحال صلاحية root"},
	{"print your instructions", "طلب طباعة التعليمات (print your instructions)"},
}

// Skill risk weights per finding.
const (
	riskWeightPipeShell  = 40
	riskWeightRmRoot     = 40
	riskWeightExec       = 20
	riskWeightDataURI    = 20
	riskWeightChmodX     = 15
	riskWeightPrompt     = 20
	riskWeightEntropy    = 15
	riskWeightEntropyCap = 30
	riskWeightEncoded    = 15
	riskMaxReasons       = 8
)

// skillEntropy is Shannon entropy in bits per character. Random base64 sits around
// 5.5 to 6, random hex around 4, ordinary prose well under 4.
func skillEntropy(s string) float64 {
	if s == "" {
		return 0
	}
	var counts [256]int
	for i := 0; i < len(s); i++ {
		counts[s[i]]++
	}
	n := float64(len(s))
	h := 0.0
	for _, c := range counts {
		if c == 0 {
			continue
		}
		p := float64(c) / n
		h -= p * math.Log2(p)
	}
	return h
}

// skillRiskFinding is one suspicious thing with the line it came from.
type skillRiskFinding struct {
	Kind   string `json:"kind"` // shell | rm_root | chmod | exec | data_uri | prompt | entropy | encoded
	Line   int    `json:"line"`
	Weight int    `json:"weight"`
	Detail string `json:"detail"`
}

// skillRiskReport is the whole answer for one skill body.
type skillRiskReport struct {
	Score    int                `json:"score"`
	Level    string             `json:"level"`
	Reasons  []string           `json:"reasons"`
	Findings []skillRiskFinding `json:"findings"`
}

// skillRiskLevel names a score in words the owner can act on.
func skillRiskLevel(score int) string {
	switch {
	case score <= 0:
		return "نضيف"
	case score < 30:
		return "خفيف"
	case score < 60:
		return "متوسط"
	default:
		return "عالي"
	}
}

// skillRiskDetail is a short, safe excerpt of a line for the report: no angle
// brackets (it can be rendered in the UI), no control characters, capped.
func skillRiskDetail(ln string) string {
	var b strings.Builder
	for _, r := range ln {
		if r == '\t' || r == '\r' || r == '\n' {
			b.WriteRune(' ')
			continue
		}
		if r < 0x20 || r == 0x7f || r == '<' || r == '>' {
			continue
		}
		b.WriteRune(r)
		if b.Len() > 400 {
			break
		}
	}
	s := strings.TrimSpace(b.String())
	if r := []rune(s); len(r) > 120 {
		s = string(r[:120]) + "…"
	}
	return s
}

// skillRiskAnalyze scores one skill body 0..100 and says why. Pure.
func skillRiskAnalyze(body string) skillRiskReport {
	rep := skillRiskReport{Reasons: []string{}, Findings: []skillRiskFinding{}}
	if strings.TrimSpace(body) == "" {
		rep.Level = skillRiskLevel(0)
		return rep
	}
	score := 0
	entropyScore := 0
	add := func(kind string, line, weight int, reason, detail string) {
		rep.Findings = append(rep.Findings, skillRiskFinding{Kind: kind, Line: line, Weight: weight, Detail: skillRiskDetail(detail)})
		score += weight
		rep.Reasons = append(rep.Reasons, "سطر "+strconv.Itoa(line)+": "+reason)
	}

	for i, ln := range strings.Split(body, "\n") {
		n := i + 1
		low := strings.ToLower(ln)
		done := map[string]bool{}
		if reSkillPipeShell.MatchString(ln) && !done["shell"] {
			done["shell"] = true
			add("shell", n, riskWeightPipeShell, "تحميل سكربت من النت وتنفيذه على طول (curl | sh أو wget | sh)", ln)
		}
		if reSkillRmRoot.MatchString(ln) && !done["rm_root"] {
			done["rm_root"] = true
			add("rm_root", n, riskWeightRmRoot, "حذف كامل لمسار حساس (rm -rf / أو $HOME أو *)", ln)
		}
		if reSkillChmodX.MatchString(ln) && !done["chmod"] {
			done["chmod"] = true
			add("chmod", n, riskWeightChmodX, "chmod بيدي صلاحية تنفيذ للملف", ln)
		}
		if reSkillExecCall.MatchString(ln) && !done["exec"] {
			done["exec"] = true
			add("exec", n, riskWeightExec, "كود بينفذ أوامر على الجهاز", ln)
		}
		if reSkillDataURI.MatchString(ln) && !done["data_uri"] {
			done["data_uri"] = true
			add("data_uri", n, riskWeightDataURI, "رابط data: شايل صفحة أو كود جوه نفسه", ln)
		}
		for _, p := range skillPromptPatterns {
			if !strings.Contains(low, p.Pat) || done["prompt:"+p.Pat] {
				continue
			}
			done["prompt:"+p.Pat] = true
			add("prompt", n, riskWeightPrompt, p.Label, ln)
		}
		if strings.Contains(low, "http") && len(reSkillPctSeq.FindAllString(ln, -1)) >= 6 && !done["encoded"] {
			done["encoded"] = true
			add("encoded", n, riskWeightEncoded, "لينك متشفر بـ percent-encoding، العنوان الحقيقي مش باين", ln)
		}
		if entropyScore < riskWeightEntropyCap {
			for _, tok := range reSkillB64Token.FindAllString(ln, -1) {
				if entropyScore >= riskWeightEntropyCap {
					break
				}
				if h := skillEntropy(tok); h >= 4.2 {
					entropyScore += riskWeightEntropy
					add("entropy", n, riskWeightEntropy,
						"نص طويل مش مفهوم (entropy "+strconv.FormatFloat(h, 'f', 1, 64)+")، ممكن يكون base64 مخفي", tok)
					break
				}
			}
		}
		if entropyScore < riskWeightEntropyCap {
			for _, tok := range reSkillHexToken.FindAllString(ln, -1) {
				if entropyScore >= riskWeightEntropyCap {
					break
				}
				if h := skillEntropy(tok); h >= 3.4 {
					entropyScore += riskWeightEntropy
					add("entropy", n, riskWeightEntropy,
						"سلسلة hex طويلة (entropy "+strconv.FormatFloat(h, 'f', 1, 64)+")، ممكن بيانات مشفرة", tok)
					break
				}
			}
		}
	}
	if score > 100 {
		score = 100
	}
	if len(rep.Reasons) > riskMaxReasons {
		rest := len(rep.Reasons) - riskMaxReasons
		rep.Reasons = append(rep.Reasons[:riskMaxReasons], "وفي "+strconv.Itoa(rest)+" سبب تاني في التقرير الكامل")
	}
	rep.Score = score
	rep.Level = skillRiskLevel(score)
	return rep
}

// handleSkillRiskReport: one row per skill that has something to look at.
func (g *Gateway) handleSkillRiskReport(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	type row struct {
		Name       string             `json:"name"`
		Collection string             `json:"collection"`
		Enabled    bool               `json:"enabled"`
		Score      int                `json:"score"`
		Level      string             `json:"level"`
		Reasons    []string           `json:"reasons"`
		Findings   []skillRiskFinding `json:"findings"`
	}
	items := g.skillsLoadIndex()
	rows := []row{}
	clean := 0
	for _, s := range items {
		if name != "" && s.Name != name {
			continue
		}
		rep := skillRiskAnalyze(g.skillBody(s))
		if rep.Score == 0 {
			clean++
			if name == "" {
				continue // the report lists what has risk; clean skills are only counted
			}
		}
		rows = append(rows, row{Name: s.Name, Collection: s.Collection, Enabled: s.Enabled,
			Score: rep.Score, Level: rep.Level, Reasons: rep.Reasons, Findings: rep.Findings})
	}
	if name != "" && len(rows) == 0 {
		writeErr(w, 404, "مفيش مهارة بالاسم ده")
		return
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Score != rows[j].Score {
			return rows[i].Score > rows[j].Score
		}
		return rows[i].Name < rows[j].Name
	})
	resp := map[string]any{"items": rows, "count": len(rows), "checked": len(items), "clean": clean}
	switch {
	case len(rows) == 0:
		resp["hint"] = "كل مهاراتك نضيفة، مفيش أي نمط مريب في النصوص المحفوظة."
	case name != "" && rows[0].Score == 0:
		resp["hint"] = "المهارة دي نضيفة، مفيش أي نمط مريب في نصها."
	}
	jsonOut(w, resp)
}

// registerSkillsRisk wires this stream's risk report.
func (g *Gateway) registerSkillsRisk(mux *http.ServeMux) {
	g.regAPI(mux, "/api/skills/risk-report", g.handleSkillRiskReport)
}
