package app

// C17: pull the code blocks out of a model answer so the UI can copy each one
// with a single click.

import (
	"net/http"
	"strings"
)

type scCodeBlock struct {
	Lang   string `json:"lang"`
	Code   string `json:"code"`
	Index  int    `json:"index"`
	Closed bool   `json:"closed"`
	Lines  int    `json:"lines"`
}

// scExtractCodeBlocks reads ``` and ~~~ fences. An unterminated fence is still
// returned (Closed=false) so nothing is lost.
func scExtractCodeBlocks(text string) []scCodeBlock {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var out []scCodeBlock
	i := 0
	for i < len(lines) {
		trimmed := strings.TrimSpace(lines[i])
		var fence string
		switch {
		case strings.HasPrefix(trimmed, "```"):
			fence = "```"
		case strings.HasPrefix(trimmed, "~~~"):
			fence = "~~~"
		}
		if fence == "" {
			i++
			continue
		}
		lang := strings.TrimSpace(strings.TrimPrefix(trimmed, fence))
		if j := strings.IndexAny(lang, " \t"); j >= 0 {
			lang = lang[:j]
		}
		var body []string
		closed := false
		i++
		for i < len(lines) {
			t := strings.TrimSpace(lines[i])
			if strings.HasPrefix(t, fence) {
				closed = true
				i++
				break
			}
			body = append(body, lines[i])
			i++
		}
		code := strings.Join(body, "\n")
		out = append(out, scCodeBlock{
			Lang:   lang,
			Code:   code,
			Index:  len(out),
			Closed: closed,
			Lines:  len(body),
		})
	}
	return out
}

func (g *Gateway) handleCodeBlocks(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		jsonOut(w, map[string]any{"ok": true, "hint": "ابعت الرد في POST وهترجع بلوكات الكود اللي فيه."})
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	blocks := scExtractCodeBlocks(in.Text)
	out := map[string]any{"count": len(blocks), "blocks": blocks}
	if len(blocks) == 0 {
		out["hint"] = "مفيش بلوكات كود في النص ده."
	}
	jsonOut(w, out)
}
