package app

// 47: checking the sources an answer points at. The app cannot prove a sentence true,
// but it can refuse to present a dead or invented link as a source: every link the
// answer carries is fetched once and marked live or dead with the real status. No key,
// no cookies, nothing kept, and the note says plainly what was and was not checked.

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var srcURLRe = regexp.MustCompile(`https?://[^\s"'<>\)\]]+`)
var srcTitleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

type srcCheck struct {
	URL    string `json:"url"`
	Status int    `json:"status"`
	OK     bool   `json:"ok"`
	Title  string `json:"title,omitempty"`
	Error  string `json:"error,omitempty"`
}

// checkOneSource asks the page itself: does it answer, and what does it call itself.
func (g *Gateway) checkOneSource(ctx context.Context, u string) srcCheck {
	out := srcCheck{URL: u}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		out.Error = "لينك مش صالح"
		return out
	}
	req.Header.Set("User-Agent", "Zaynox-sourcecheck/1.0")
	cl := &http.Client{Timeout: 6 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		out.Error = "مش راضي يفتح"
		return out
	}
	defer resp.Body.Close()
	out.Status = resp.StatusCode
	out.OK = resp.StatusCode >= 200 && resp.StatusCode < 400
	if out.OK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if m := srcTitleRe.FindSubmatch(b); len(m) == 2 {
			out.Title = strings.TrimSpace(strings.Join(strings.Fields(string(m[1])), " "))
			if len([]rune(out.Title)) > 120 {
				out.Title = string([]rune(out.Title)[:120])
			}
		}
	} else {
		out.Error = "الصفحة ردت " + itoa(resp.StatusCode)
	}
	return out
}

func (g *Gateway) handleSourcesCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "method")
		return
	}
	var in struct {
		Text    string   `json:"text"`
		URLs    []string `json:"urls"`
		Project string   `json:"project"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	urls := in.URLs
	if len(urls) == 0 {
		urls = srcURLRe.FindAllString(in.Text, -1)
	}
	seen := map[string]bool{}
	var list []string
	for _, u := range urls {
		u = strings.TrimRight(strings.TrimSpace(u), ".,;:)")
		if u == "" || seen[u] || (!strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://")) {
			continue
		}
		seen[u] = true
		list = append(list, u)
		if len(list) == 8 { // one answer never needs more, and every check costs a fetch
			break
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	out := make([]srcCheck, 0, len(list))
	for _, u := range list {
		out = append(out, g.checkOneSource(ctx, u))
	}
	dir := ""
	if in.Project != "" && projectNameRe.MatchString(in.Project) {
		if d := g.projectDir(in.Project); d != "" {
			if _, err := os.Stat(d); err == nil {
				dir = d
			}
		}
	}
	claims := g.classifyClaims(in.Text, dir)
	counts := map[string]int{"link": 0, "project": 0, "model": 0}
	for _, c := range claims {
		counts[c.Evidence]++
	}
	jsonOut(w, map[string]any{"ok": true, "sources": out, "claims": claims, "counts": counts,
		"note": "الفحص بيقول إن اللينك بيفتح وإيه عنوانه، وإن كل ادعاء مصدره لينك أو ملف في المشروع أو دماغ الموديل، مش إن الكلام اللي جنبه صح"})
}

type srcClaim struct {
	Text     string `json:"text"`
	Evidence string `json:"evidence"` // link | project | model
}

var srcFileExtRe = regexp.MustCompile(`\.(go|py|js|ts|tsx|jsx|rs|java|rb|php|cs|md|json|ya?ml|toml|txt|sh)$`)

// srcSplitClaims cuts an answer into the sentences a person would check one by one. A
// dot only ends a sentence when a space or the end of the text follows it, so a file name
// like main.go stays inside its sentence instead of being cut in half.
func srcSplitClaims(text string) []string {
	r := []rune(text)
	out := make([]string, 0, 8)
	start := 0
	for i := 0; i < len(r); i++ {
		brk := false
		switch r[i] {
		case '!', '?', '\n':
			brk = true
		case '.':
			if i+1 == len(r) || r[i+1] == ' ' || r[i+1] == '\t' || r[i+1] == '\n' {
				brk = true
			}
		}
		if brk {
			out = append(out, string(r[start:i+1]))
			start = i + 1
		}
	}
	if start < len(r) {
		out = append(out, string(r[start:]))
	}
	return out
}

// classifyClaims labels where the evidence for each sentence of an answer lives: a link
// inside it, a file of the project it names, or nothing at all. "model" is the honest
// one: a sentence that came from the model's own memory and that this check cannot
// prove, so the answer says so instead of passing it off as sourced.
func (g *Gateway) classifyClaims(text, dir string) []srcClaim {
	out := make([]srcClaim, 0, 4)
	for _, raw := range srcSplitClaims(text) {
		c := strings.TrimSpace(strings.Join(strings.Fields(raw), " "))
		if len([]rune(c)) < 8 {
			continue
		}
		ev := "model"
		if srcURLRe.MatchString(c) {
			ev = "link"
		} else if dir != "" && srcNamesAProjectFile(c, dir) {
			ev = "project"
		}
		out = append(out, srcClaim{c, ev})
		if len(out) == 12 {
			break
		}
	}
	return out
}

// srcNamesAProjectFile is true when the claim names a path that really exists in the
// project, written plainly or in backticks, with a slash or a code extension.
func srcNamesAProjectFile(c, dir string) bool {
	fields := strings.FieldsFunc(c, func(r rune) bool {
		switch r {
		case ' ', '`', '"', '\'', '(', ')', ',', ';', '،', ':':
			return true
		}
		return false
	})
	for _, tok := range fields {
		t := strings.Trim(tok, ".:;'\"`")
		if len(t) < 4 || strings.Contains(t, "://") {
			continue
		}
		if !strings.Contains(t, "/") && !srcFileExtRe.MatchString(t) {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(t))); err == nil {
			return true
		}
	}
	return false
}
