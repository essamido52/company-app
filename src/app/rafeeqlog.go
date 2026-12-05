package app

// Item 218, part one: the Rafeeq log. Every chat request that comes through a
// friend's approved device is written to data/rafeeq.jsonl with the device, the
// model, the status code and how long it took, so Mo can see what the friends'
// build is actually doing. The friend sees only their own device's lines; the
// owner sees everything. Nothing else is recorded: no prompt text, no keys.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type rafeeqEvent struct {
	TS     string `json:"ts"`
	Device string `json:"device"`
	Model  string `json:"model"`
	Status int    `json:"status"`
	MS     int64  `json:"ms"`
}

type rafeeqLogStats struct {
	Total  int   `json:"total"`
	Today  int   `json:"today"`
	OK     int   `json:"ok"`
	Failed int   `json:"failed"`
	AvgMS  int64 `json:"avg_ms"`
}

func (g *Gateway) rafeeqLogPath() string { return filepath.Join(g.P.Data(), "rafeeq.jsonl") }

func (g *Gateway) logRafeeq(ev rafeeqEvent) {
	if g == nil {
		return
	}
	if err := os.MkdirAll(g.P.Data(), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(g.rafeeqLogPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(ev)
	f.Write(append(b, '\n'))
}

// rafeeqLog reads the newest n lines, newest last, keeping only one device when
// a device id is given.
func (g *Gateway) rafeeqLog(n int, device string) []rafeeqEvent {
	if n <= 0 || n > 1000 {
		n = 100
	}
	b, err := os.ReadFile(g.rafeeqLogPath())
	if err != nil {
		return nil
	}
	var all []rafeeqEvent
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var ev rafeeqEvent
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		if device != "" && ev.Device != device {
			continue
		}
		all = append(all, ev)
	}
	if len(all) > n {
		all = all[len(all)-n:]
	}
	return all
}

func rafeeqStatsOf(events []rafeeqEvent, today string) rafeeqLogStats {
	st := rafeeqLogStats{Total: len(events)}
	var sum int64
	for _, ev := range events {
		if strings.HasPrefix(ev.TS, today) {
			st.Today++
		}
		if ev.Status >= 200 && ev.Status < 400 {
			st.OK++
		} else {
			st.Failed++
		}
		sum += ev.MS
	}
	if len(events) > 0 {
		st.AvgMS = sum / int64(len(events))
	}
	return st
}

// statusRec keeps the status code the proxy wrote so the log can say whether the
// friend's request worked, and forwards Flush so streaming still works.
type statusRec struct {
	http.ResponseWriter
	code int
}

func (s *statusRec) WriteHeader(code int) {
	if s.code == 0 {
		s.code = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRec) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// rafeeqChat is the friends' chat endpoint: it proxies like before and records
// one line per request.
func (g *Gateway) rafeeqChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	device := strings.TrimSpace(r.Header.Get("X-Device-Id"))
	var model string
	if b, err := io.ReadAll(io.LimitReader(r.Body, 8<<20)); err == nil {
		var in struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(b, &in)
		model = in.Model
		r.Body = io.NopCloser(bytes.NewReader(b))
	}
	rec := &statusRec{ResponseWriter: w}
	start := time.Now()
	g.Proxy(rec, r)
	code := rec.code
	if code == 0 {
		code = 200
	}
	g.logRafeeq(rafeeqEvent{TS: time.Now().Format(time.RFC3339), Device: device, Model: model, Status: code, MS: time.Since(start).Milliseconds()})
}

// handleRafeeqLogOwner is the owner's view of the log: every device.
func (g *Gateway) handleRafeeqLogOwner(w http.ResponseWriter, r *http.Request) {
	n, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	events := g.rafeeqLog(n, strings.TrimSpace(r.URL.Query().Get("device")))
	stats := rafeeqStatsOf(events, time.Now().Format("2006-01-02"))
	jsonOut(w, map[string]any{"events": events, "stats": stats, "count": len(events)})
}

// handleRafeeqLogFriend is the friend's view: only their own device, and nothing
// at all when the device header is missing.
func (g *Gateway) handleRafeeqLogFriend(w http.ResponseWriter, r *http.Request) {
	device := strings.TrimSpace(r.Header.Get("X-Device-Id"))
	if device == "" {
		jsonOut(w, map[string]any{"events": []rafeeqEvent{}, "note": "الجهاز مش معرّف، فمفيش سجل يتعرض."})
		return
	}
	events := g.rafeeqLog(50, device)
	jsonOut(w, map[string]any{"events": events, "stats": rafeeqStatsOf(events, time.Now().Format("2006-01-02"))})
}
