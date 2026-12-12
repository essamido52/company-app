package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// 175: نبضة من الباك-إند كل ١٠ ثواني فيها الـpid وحالة كل تشغيل. لو العملية ماتت،
// آخر سطر في النبضة بيقول بالظبط هي وقفت امتى وعلى أنهي نقطة، بدل ما الواجهة تسكت.

// Beat is one heartbeat as it is written to disk and served over the API.
type Beat struct {
	PID   int               `json:"pid"`
	TS    string            `json:"ts"`
	Up    int64             `json:"up_seconds"`
	Runs  map[string]string `json:"runs"`
	Items map[string]string `json:"items,omitempty"`
}

// beatPath is the file the next process reads to know the last sign of life.
func (g *Gateway) beatPath() string { return filepath.Join(g.P.Data(), "backend-beat.json") }

// beatLog is the append-only trail: one line every ten seconds.
func (g *Gateway) beatLog() string { return filepath.Join(g.P.Data(), "backend-beat.log") }

// writeBeat writes the current beat atomically and appends one line to the trail.
func (g *Gateway) writeBeat(start time.Time) Beat {
	b := Beat{PID: os.Getpid(), TS: time.Now().Format(time.RFC3339),
		Up: int64(time.Since(start).Seconds()), Runs: map[string]string{}, Items: map[string]string{}}
	func() {
		defer func() { _ = recover() }() // a beat must never take the process down
		e := g.engine()
		e.mu.Lock()
		runs := make([]string, 0, len(e.runs))
		for p := range e.runs {
			runs = append(runs, p)
		}
		e.mu.Unlock()
		for _, p := range runs {
			st := e.State(p)
			b.Runs[p] = st.Status
			if st.Item > 0 {
				b.Items[p] = st.Text
			}
		}
	}()
	g.beatMu.Lock()
	g.lastBeat = b
	g.beatMu.Unlock()
	raw, _ := json.Marshal(b)
	tmp := g.beatPath() + ".tmp"
	if os.WriteFile(tmp, raw, 0o644) == nil {
		_ = os.Rename(tmp, g.beatPath())
	}
	if f, err := os.OpenFile(g.beatLog(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		_, _ = f.WriteString(b.TS + " pid=" + strconv.Itoa(b.PID) + " runs=" + oneLine(b.Runs) + "\n")
		_ = f.Close()
	}
	return b
}

// oneLine renders the run states as a single log line: proj=status,proj=status.
func oneLine(m map[string]string) string {
	out := ""
	for k, v := range m {
		if out != "" {
			out += ","
		}
		out += k + "=" + v
	}
	if out == "" {
		out = "none"
	}
	return out
}

// startHeartbeat keeps writing the beat until stop is called.
func (g *Gateway) startHeartbeat(every time.Duration) (stop func()) {
	if every <= 0 {
		every = 10 * time.Second
	}
	done := make(chan struct{})
	start := time.Now()
	g.writeBeat(start) // one immediately, so the file exists from second zero
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				g.writeBeat(start)
			}
		}
	}()
	// 176: stop waits for the writer to return. A test that removed its folder while a
	// beat was still being written failed on Windows with "file in use", not on Linux.
	return func() { close(done); wg.Wait() }
}

// currentBeat is what the API serves: the last beat written, or a fresh one when
// the heartbeat has not run yet (tests, first second of a start).
func (g *Gateway) currentBeat() Beat {
	g.beatMu.Lock()
	b := g.lastBeat
	g.beatMu.Unlock()
	if b.TS == "" {
		b = Beat{PID: os.Getpid(), TS: time.Now().Format(time.RFC3339), Runs: map[string]string{}}
	}
	return b
}

// lastBeatBeforeStartup reports the beat the previous process left behind, so a
// crash is visible instead of silent. A beat from this same pid is not a crash.
func (g *Gateway) lastBeatBeforeStartup() (Beat, bool) {
	var b Beat
	if readJSON(g.beatPath(), &b) != nil {
		return b, false
	}
	if b.PID == os.Getpid() || b.TS == "" {
		return b, false
	}
	return b, true
}

// notePreviousLife writes the previous process's last sign of life to the crash
// log, so a restart after a crash has a time and a point in the record.
func (g *Gateway) notePreviousLife() {
	b, ok := g.lastBeatBeforeStartup()
	if !ok {
		return
	}
	g.CrashLog("restart-after-crash", "", "previous pid "+strconv.Itoa(b.PID)+" last beat "+b.TS+" runs "+oneLine(b.Runs), nil)
}
