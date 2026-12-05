package app

// 47: checking the sources an answer points at. The app cannot prove a sentence true,
// but it can refuse to present a dead or invented link as a source: every link the
// answer carries is fetched once and marked live or dead with the real status. No key,
// no cookies, nothing kept, and the note says plainly what was and was not checked.

import (
	"context"
	"io"
	"net/http"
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
		Text string   `json:"text"`
		URLs []string `json:"urls"`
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
	jsonOut(w, map[string]any{"ok": true, "sources": out,
		"note": "الفحص بيقول إن اللينك بيفتح وإيه عنوانه، مش إن الكلام اللي جنبه صح"})
}
