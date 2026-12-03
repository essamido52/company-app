package app

// Stream E4: prompt compression (inspired by LLMLingua, no local model). It
// shrinks a long prompt by removing repeated lines, blank runs and decoration
// lines. It never touches fenced code, indented/code-looking lines, or any line
// that contains a digit. Before/after sizes are measured and logged to
// data/promptcompress.jsonl.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

var pcMu sync.Mutex

var (
	pcDecor   = regexp.MustCompile(`^[\s\-=_*#~.]{3,}$`)
	pcCodeish = regexp.MustCompile("[{};=<>()\\[\\]`$\\\\|]")
	pcSpaces  = regexp.MustCompile(`[ \t]{2,}`)
)

type PromptCompressResult struct {
	Text         string `json:"text"`
	BeforeBytes  int    `json:"before_bytes"`
	AfterBytes   int    `json:"after_bytes"`
	BeforeLines  int    `json:"before_lines"`
	AfterLines   int    `json:"after_lines"`
	BeforeWords  int    `json:"before_words"`
	AfterWords   int    `json:"after_words"`
	SavedPercent int    `json:"saved_percent"`
}

func pcHasDigit(s string) bool {
	for _, r := range s {
		if unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func pcProtected(l string) bool {
	if pcHasDigit(l) || pcCodeish.MatchString(l) {
		return true
	}
	return strings.HasPrefix(l, "\t") || strings.HasPrefix(l, "    ")
}

// compressPrompt is pure: same input, same output.
func compressPrompt(in string) PromptCompressResult {
	res := PromptCompressResult{BeforeBytes: len(in), BeforeWords: len(strings.Fields(in))}
	norm := strings.ReplaceAll(in, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	res.BeforeLines = len(lines)
	var out []string
	seen := map[string]bool{}
	inCode := false
	blank := false
	for _, raw := range lines {
		if strings.HasPrefix(strings.TrimSpace(raw), "```") {
			inCode = !inCode
			out = append(out, raw)
			blank = false
			continue
		}
		if inCode {
			out = append(out, raw)
			continue
		}
		if pcProtected(raw) {
			out = append(out, raw)
			blank = false
			continue
		}
		l := strings.TrimRight(raw, " \t")
		if strings.TrimSpace(l) == "" {
			if !blank && len(out) > 0 {
				out = append(out, "")
			}
			blank = true
			continue
		}
		blank = false
		if pcDecor.MatchString(l) {
			continue
		}
		l = pcSpaces.ReplaceAllString(l, " ")
		key := strings.ToLower(strings.TrimSpace(l))
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, l)
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	res.Text = strings.Join(out, "\n")
	res.AfterBytes = len(res.Text)
	res.AfterWords = len(strings.Fields(res.Text))
	res.AfterLines = len(out)
	if res.BeforeBytes > 0 && res.AfterBytes < res.BeforeBytes {
		res.SavedPercent = (res.BeforeBytes - res.AfterBytes) * 100 / res.BeforeBytes
	}
	if !utf8.ValidString(res.Text) { // never hand back broken text
		res.Text = in
		res.AfterBytes, res.AfterWords, res.AfterLines, res.SavedPercent = res.BeforeBytes, res.BeforeWords, res.BeforeLines, 0
	}
	return res
}

func (g *Gateway) promptCompressPath() string {
	return filepath.Join(g.P.Data(), "promptcompress.jsonl")
}

func (g *Gateway) logPromptCompress(r PromptCompressResult) {
	pcMu.Lock()
	defer pcMu.Unlock()
	if os.MkdirAll(g.P.Data(), 0o755) != nil {
		return
	}
	row := map[string]any{"time": time.Now().UTC().Format(time.RFC3339), "before_bytes": r.BeforeBytes, "after_bytes": r.AfterBytes,
		"before_words": r.BeforeWords, "after_words": r.AfterWords, "saved_percent": r.SavedPercent}
	b, _ := json.Marshal(row)
	f, err := os.OpenFile(g.promptCompressPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(b, '\n'))
}

func (g *Gateway) registerPromptCompress(mux *http.ServeMux) {
	g.regAPI(mux, "/api/promptcompress", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			streamEJSON(w, 405, map[string]any{"error": "POST بس"})
			return
		}
		var in struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&in); err != nil || in.Text == "" {
			streamEJSON(w, 400, map[string]any{"error": "ابعت text فيه البرومبت"})
			return
		}
		res := compressPrompt(in.Text)
		g.logPromptCompress(res)
		streamEJSON(w, 200, res)
	})
}
