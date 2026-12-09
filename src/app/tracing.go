package app

// Stream E3: local tracing (inspired by Langfuse, fully local). One trace per
// request with spans (prompt build, routing, attempts, result). Traces go to
// data/traces.jsonl only. Nothing is sent anywhere. Read them with
// /api/traces?limit= and /api/traces/summary.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var trMu sync.Mutex
var trSeq int64

type TraceSpan struct {
	Name   string            `json:"name"` // prompt_build routing attempt result ...
	Start  string            `json:"start"`
	Ms     int64             `json:"ms"`
	Status string            `json:"status"` // ok error
	Attrs  map[string]string `json:"attrs,omitempty"`
}

type Trace struct {
	ID      string      `json:"id"`
	Time    string      `json:"time"`
	Project string      `json:"project,omitempty"`
	Model   string      `json:"model,omitempty"`
	Status  string      `json:"status"`
	Ms      int64       `json:"ms"`
	Spans   []TraceSpan `json:"spans"`

	g     *Gateway
	start time.Time
	mu    *sync.Mutex
}

func (g *Gateway) tracesPath() string { return filepath.Join(g.P.Data(), "traces.jsonl") }

// StartTrace begins a trace. Call Span for each step and End once.
func (g *Gateway) StartTrace(project string) *Trace {
	trMu.Lock()
	trSeq++
	id := "tr-" + strconv.FormatInt(time.Now().UnixNano(), 36) + "-" + strconv.FormatInt(trSeq, 10)
	trMu.Unlock()
	now := time.Now()
	return &Trace{ID: id, Time: now.UTC().Format(time.RFC3339), Project: project, Status: "ok", Spans: []TraceSpan{}, g: g, start: now, mu: &sync.Mutex{}}
}

// Span records a finished step. began is when it started.
func (t *Trace) Span(name string, began time.Time, err error, attrs map[string]string) {
	s := TraceSpan{Name: name, Start: began.UTC().Format(time.RFC3339Nano), Ms: time.Since(began).Milliseconds(), Status: "ok", Attrs: attrs}
	if err != nil {
		s.Status = "error"
		if s.Attrs == nil {
			s.Attrs = map[string]string{}
		}
		s.Attrs["error"] = err.Error()
	}
	t.mu.Lock()
	t.Spans = append(t.Spans, s)
	t.mu.Unlock()
}

// SpanBetween records a finished step with an end the caller measured, for work whose
// wait happened inside another call (the free model's 45 s gap).
func (t *Trace) SpanBetween(name string, began, ended time.Time, err error, attrs map[string]string) {
	s := TraceSpan{Name: name, Start: began.UTC().Format(time.RFC3339Nano), Ms: ended.Sub(began).Milliseconds(), Status: "ok", Attrs: attrs}
	if err != nil {
		s.Status = "error"
		if s.Attrs == nil {
			s.Attrs = map[string]string{}
		}
		s.Attrs["error"] = err.Error()
	}
	t.mu.Lock()
	t.Spans = append(t.Spans, s)
	t.mu.Unlock()
}

// End finishes the trace and appends it to data/traces.jsonl.
func (t *Trace) End(model string, err error) {
	t.mu.Lock()
	t.Model = model
	t.Ms = time.Since(t.start).Milliseconds()
	if err != nil {
		t.Status = "error"
	}
	b, _ := json.Marshal(t)
	t.mu.Unlock()
	trMu.Lock()
	defer trMu.Unlock()
	if os.MkdirAll(t.g.P.Data(), 0o755) != nil {
		return
	}
	f, e := os.OpenFile(t.g.tracesPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if e != nil {
		return
	}
	defer f.Close()
	f.Write(append(b, '\n'))
}

// readTraces returns up to n traces, newest first.
func (g *Gateway) readTraces(n int) []Trace {
	trMu.Lock()
	defer trMu.Unlock()
	b, _ := os.ReadFile(g.tracesPath())
	out := []Trace{}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	for i := len(lines) - 1; i >= 0 && len(out) < n; i-- {
		var t Trace
		if json.Unmarshal([]byte(lines[i]), &t) == nil && t.ID != "" {
			out = append(out, t)
		}
	}
	return out
}

type TraceSummary struct {
	Traces    int              `json:"traces"`
	Errors    int              `json:"errors"`
	AvgMs     int64            `json:"avg_ms"`
	P95Ms     int64            `json:"p95_ms"`
	ByModel   map[string]int   `json:"by_model"`
	SpanAvgMs map[string]int64 `json:"span_avg_ms"`
}

func summarizeTraces(ts []Trace) TraceSummary {
	s := TraceSummary{ByModel: map[string]int{}, SpanAvgMs: map[string]int64{}}
	var total int64
	var ms []int64
	sp := map[string][2]int64{}
	for _, t := range ts {
		s.Traces++
		if t.Status == "error" {
			s.Errors++
		}
		total += t.Ms
		ms = append(ms, t.Ms)
		if t.Model != "" {
			s.ByModel[t.Model]++
		}
		for _, x := range t.Spans {
			v := sp[x.Name]
			sp[x.Name] = [2]int64{v[0] + x.Ms, v[1] + 1}
		}
	}
	if s.Traces > 0 {
		s.AvgMs = total / int64(s.Traces)
		sort.Slice(ms, func(i, j int) bool { return ms[i] < ms[j] })
		idx := (len(ms)*95 + 99) / 100
		if idx > 0 {
			idx--
		}
		s.P95Ms = ms[idx]
	}
	for k, v := range sp {
		s.SpanAvgMs[k] = v[0] / v[1]
	}
	return s
}

func (g *Gateway) registerTracing(mux *http.ServeMux) {
	g.regAPI(mux, "/api/traces", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if n <= 0 || n > 500 {
			n = 50
		}
		streamEJSON(w, 200, map[string]any{"traces": g.readTraces(n), "local_only": true})
	})
	g.regAPI(mux, "/api/traces/summary", func(w http.ResponseWriter, r *http.Request) {
		ts := g.readTraces(1000)
		out := map[string]any{"summary": summarizeTraces(ts), "local_only": true}
		if len(ts) == 0 {
			out["hint"] = "لسه مفيش traces متسجلة"
		}
		streamEJSON(w, 200, out)
	})
}
