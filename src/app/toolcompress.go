package app

// Tool-result compression (Mo 10:17 AM): tool output goes into the model prompt,
// and raw tool output is often mostly noise (blank lines, repeated log lines,
// base64 blobs). This shrinks it before sending and records the real measured
// saving, so the numbers shown are measured, never estimated percentages.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const (
	toolResultMaxChars = 8000 // per tool result inside a prompt
	fileCtxMaxChars    = 24000
)

var compressMu sync.Mutex

type compressRow struct {
	Time   string `json:"time"`
	Kind   string `json:"kind"`
	Before int    `json:"before"`
	After  int    `json:"after"`
}

func (g *Gateway) compressLogPath() string { return filepath.Join(g.P.Data(), "compress.jsonl") }

// compressText returns the shrunk text plus the real before/after sizes.
func compressText(s string, max int) (string, int, int) {
	before := len(s)
	if before == 0 {
		return s, 0, 0
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	var keep []string
	blank, dup := 0, 0
	var prev string
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if t == "" {
			blank++
			if blank > 1 { // at most one blank line in a row
				continue
			}
		} else {
			blank = 0
		}
		if t != "" && t == prev { // compare against the last non-empty line, so blank lines do not hide repeats
			dup++
			if dup >= 2 { // keep at most two identical lines in a row
				continue
			}
		} else if t != "" {
			dup = 0
		}
		if len(ln) > 600 && !strings.Contains(ln, " ") { // one giant unbroken token (base64, minified blob)
			ln = utf8clip(ln, 300) + "…[اتقص نص طويل مش مفهوم]…" + utf8tail(ln, 100)
		}
		keep = append(keep, ln)
		if t != "" {
			prev = t // blanks must not reset the repeat detector
		}
	}
	out := strings.Join(keep, "\n")
	for strings.Contains(out, "\n\n\n") { // a dropped repeated line can leave a run of blanks
		out = strings.ReplaceAll(out, "\n\n\n", "\n\n")
	}
	out = strings.TrimSpace(out)
	if len(out) > max {
		head := max * 6 / 10
		tail := max - head
		cut := len(out) - head - tail
		out = out[:head] + "\n…[اتشال " + strconv.Itoa(cut) + " حرف من النص الطويل]…\n" + out[len(out)-tail:]
	}
	return out, before, len(out)
}

// compressAndLog compresses and records the measured sizes.
func (g *Gateway) compressAndLog(kind, s string, max int) (string, int, int) {
	out, before, after := compressText(s, max)
	if before == after {
		return out, before, after
	}
	compressMu.Lock()
	defer compressMu.Unlock()
	if _, err := os.Stat(g.P.Data()); err != nil {
		return out, before, after
	}
	f, err := os.OpenFile(g.compressLogPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return out, before, after
	}
	defer f.Close()
	b, _ := json.Marshal(compressRow{Time: g.now().Format("2006-01-02 15:04:05"), Kind: kind, Before: before, After: after})
	f.Write(append(b, '\n'))
	return out, before, after
}

func (g *Gateway) compressStats() map[string]any {
	b, err := os.ReadFile(g.compressLogPath())
	if err != nil {
		return map[string]any{"runs": 0, "chars_before": 0, "chars_after": 0, "saved": 0, "saved_pct": 0.0, "by_kind": map[string]int{}}
	}
	runs, before, after := 0, 0, 0
	byKind := map[string]int{}
	for _, ln := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var r compressRow
		if strings.TrimSpace(ln) != "" && json.Unmarshal([]byte(ln), &r) == nil {
			runs++
			before += r.Before
			after += r.After
			byKind[r.Kind] += r.Before - r.After
		}
	}
	saved := before - after
	pctSaved := 0.0
	if before > 0 {
		pctSaved = float64(saved) * 100 / float64(before)
	}
	return map[string]any{"runs": runs, "chars_before": before, "chars_after": after,
		"saved": saved, "saved_pct": pctSaved, "by_kind": byKind}
}

func (g *Gateway) registerCompress(mux *http.ServeMux) {
	g.regAPI(mux, "/api/compress/stats", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, g.compressStats())
	})
}
