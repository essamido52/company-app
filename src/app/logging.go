package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type logEntry struct {
	Time      string       `json:"time"`
	Requested string       `json:"requested"`
	Result    string       `json:"result"`
	Ms        int64        `json:"ms"`
	Attempts  []attemptLog `json:"attempts"`
}

func (g *Gateway) logRequest(req string, at []attemptLog, d time.Duration, result string) {
	e := logEntry{Time: g.now().Format(time.RFC3339), Requested: req, Result: result, Ms: d.Milliseconds(), Attempts: at}
	b, _ := json.Marshal(e)
	g.logMu.Lock()
	defer g.logMu.Unlock()
	os.MkdirAll(g.P.Logs(), 0o755)
	f, err := os.OpenFile(filepath.Join(g.P.Logs(), "gateway-"+g.now().Format("2006-01-02")+".jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(b, '\n'))
}

// chatTiming is one line per chat message: how much of the wait was ours and how much was
// the model. The owner asked for real numbers, not guesses, so the split is written down.
type chatTiming struct {
	Time    string `json:"time"`
	Kind    string `json:"kind"`
	Path    string `json:"path"`
	Project string `json:"project"`
	Model   string `json:"model"`
	Msgs    int    `json:"msgs"`
	Chars   int    `json:"chars"`
	PreMs   int64  `json:"pre_ms"`
	ModelMs int64  `json:"model_ms"`
	TotalMs int64  `json:"total_ms"`
	Result  string `json:"result"`
	Note    string `json:"note,omitempty"`
}

// logChat appends the timing of one chat message to the same daily file as the calls.
func (g *Gateway) logChat(e chatTiming) {
	e.Time = g.now().Format(time.RFC3339)
	e.Kind = "chat"
	b, _ := json.Marshal(e)
	g.logMu.Lock()
	defer g.logMu.Unlock()
	os.MkdirAll(g.P.Logs(), 0o755)
	f, err := os.OpenFile(filepath.Join(g.P.Logs(), "gateway-"+g.now().Format("2006-01-02")+".jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(b, '\n'))
}

// pruneLogs keeps the app's storage small: request logs older than 7 days are deleted,
// and an oversized restart.log keeps only its tail. Project files are never touched here.
func (g *Gateway) pruneLogs() {
	dir := g.P.Logs()
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := g.now().Add(-7 * 24 * time.Hour)
	for _, e := range ents {
		name := e.Name()
		if !strings.HasPrefix(name, "gateway-") || !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		day := strings.TrimSuffix(strings.TrimPrefix(name, "gateway-"), ".jsonl")
		t, err := time.Parse("2006-01-02", day)
		if err != nil || t.Before(cutoff) {
			os.Remove(filepath.Join(dir, name))
		}
	}
	keepTail(filepath.Join(dir, "restart.log"), 256*1024, 64*1024)
}

// keepTail truncates the file to its last max bytes when it grows past limit,
// starting the kept part at a line boundary.
func keepTail(path string, limit, max int64) {
	st, err := os.Stat(path)
	if err != nil || st.Size() <= limit {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	buf := make([]byte, max)
	n, _ := f.ReadAt(buf, st.Size()-max)
	buf = buf[:n]
	if i := strings.IndexByte(string(buf), '\n'); i >= 0 && i+1 < len(buf) {
		buf = buf[i+1:]
	}
	os.WriteFile(path, buf, 0o644)
}
