package app

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Stream 2, item 29: offline queue. Local features keep working offline. A request that needs the
// internet (a model call through /v1/...) is queued when there is no connection and replayed
// through the gateway's own handler automatically once the connection is back.

const queueMaxAttempts = 8

type queueItem struct {
	ID       string          `json:"id"`
	Created  string          `json:"created"`
	Path     string          `json:"path"`
	Body     json.RawMessage `json:"body"`
	Status   string          `json:"status"` // queued | done | failed | canceled
	Attempts int             `json:"attempts"`
	LastErr  string          `json:"last_error,omitempty"`
	Code     int             `json:"code,omitempty"`
	Result   string          `json:"result,omitempty"`
	DoneAt   string          `json:"done_at,omitempty"`
}

var (
	queueMu      sync.Mutex
	queueOnline  = map[*Gateway]func() bool{} // test hook per gateway
	queueStarted = map[*Gateway]bool{}
)

func (g *Gateway) queuePath() string { return filepath.Join(g.P.Data(), "offline_queue.jsonl") }

func (g *Gateway) isOnline() bool {
	queueMu.Lock()
	f := queueOnline[g]
	queueMu.Unlock()
	if f != nil {
		return f()
	}
	for _, addr := range []string{"1.1.1.1:443", "8.8.8.8:53", "9.9.9.9:443"} {
		c, err := net.DialTimeout("tcp", addr, 3*time.Second)
		if err == nil {
			c.Close()
			return true
		}
	}
	return false
}

func (g *Gateway) queueLoadLocked() []queueItem {
	b, err := os.ReadFile(g.queuePath())
	if err != nil {
		return nil
	}
	var out []queueItem
	for _, ln := range strings.Split(string(b), "\n") {
		var it queueItem
		if strings.TrimSpace(ln) != "" && json.Unmarshal([]byte(ln), &it) == nil && it.ID != "" {
			out = append(out, it)
		}
	}
	return out
}

func (g *Gateway) queueSaveLocked(items []queueItem) error {
	if _, err := os.Stat(g.P.Data()); err != nil {
		return err // never recreate a data dir that was removed (test cleanup, uninstall)
	}
	var buf bytes.Buffer
	for _, it := range items {
		b, _ := json.Marshal(it)
		buf.Write(b)
		buf.WriteByte('\n')
	}
	tmp := g.queuePath() + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, g.queuePath())
}

func queueValidPath(p string) bool {
	return strings.HasPrefix(p, "/v1/") && !strings.Contains(p, "..") && len(p) < 100
}

// queueBody forces non-streaming: a queued reply is stored, there is no live client to stream to.
func queueBody(raw json.RawMessage) (json.RawMessage, bool) {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return nil, false
	}
	m["stream"] = false
	b, _ := json.Marshal(m)
	return b, true
}

func (g *Gateway) queueSend(path string, body []byte) (int, string) {
	req := httptest.NewRequest("POST", "http://127.0.0.1"+path, bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:1" // an internal replay is the local app talking to itself
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, req)
	res := rec.Body.String()
	if len(res) > 64*1024 {
		res = res[:64*1024]
	}
	return rec.Code, res
}

// queueFlush replays queued items. 2xx and 4xx (the request itself is wrong) end the item; 5xx
// or a lost connection keep it queued up to queueMaxAttempts.
func (g *Gateway) queueFlush() (sent int) {
	if !g.isOnline() {
		return 0
	}
	queueMu.Lock()
	items := g.queueLoadLocked()
	var todo []queueItem
	for _, it := range items {
		if it.Status == "queued" {
			todo = append(todo, it)
		}
	}
	queueMu.Unlock()
	for _, it := range todo {
		code, res := g.queueSend(it.Path, it.Body)
		queueMu.Lock()
		cur := g.queueLoadLocked()
		for i := range cur {
			if cur[i].ID != it.ID || cur[i].Status != "queued" {
				continue
			}
			cur[i].Attempts++
			cur[i].Code = code
			if code >= 500 {
				cur[i].LastErr = "HTTP " + s2itoa(code)
				if cur[i].Attempts >= queueMaxAttempts {
					cur[i].Status = "failed"
				}
			} else {
				cur[i].Status, cur[i].Result, cur[i].LastErr = "done", res, ""
				cur[i].DoneAt = g.now().Format(time.RFC3339)
				sent++
			}
			g.queueSaveLocked(cur)
		}
		queueMu.Unlock()
		if code >= 500 && !g.isOnline() {
			break
		}
	}
	if sent > 0 {
		g.logDecision("queue", "sent "+s2itoa(sent)+" queued requests", "internet is back")
	}
	return sent
}

func (g *Gateway) startQueueWorker() {
	queueMu.Lock()
	if queueStarted[g] {
		queueMu.Unlock()
		return
	}
	queueStarted[g] = true
	queueMu.Unlock()
	go func() {
		for range time.Tick(20 * time.Second) {
			g.queueFlush()
		}
	}()
}

func (g *Gateway) queueAdd(path string, body json.RawMessage) (queueItem, error) {
	idb := make([]byte, 6)
	rand.Read(idb)
	it := queueItem{ID: hex.EncodeToString(idb), Created: g.now().Format(time.RFC3339), Path: path, Body: body, Status: "queued"}
	queueMu.Lock()
	defer queueMu.Unlock()
	items := append(g.queueLoadLocked(), it)
	if len(items) > 500 { // keep storage small: drop oldest finished ones first
		var keep []queueItem
		drop := len(items) - 500
		for _, x := range items {
			if drop > 0 && x.Status != "queued" {
				drop--
				continue
			}
			keep = append(keep, x)
		}
		items = keep
	}
	return it, g.queueSaveLocked(items)
}

func (g *Gateway) registerStream2Queue(mux *http.ServeMux) {
	g.regAPI(mux, "/api/queue/status", func(w http.ResponseWriter, r *http.Request) {
		queueMu.Lock()
		items := g.queueLoadLocked()
		queueMu.Unlock()
		c := map[string]int{}
		for _, it := range items {
			c[it.Status]++
		}
		jsonOut(w, map[string]any{"online": g.isOnline(), "counts": c})
	})
	// submit: send now when online, otherwise queue (202).
	g.regAPI(mux, "/api/queue/submit", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Path string          `json:"path"`
			Body json.RawMessage `json:"body"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		if in.Path == "" {
			in.Path = "/v1/chat/completions"
		}
		body, ok := queueBody(in.Body)
		if !queueValidPath(in.Path) || !ok {
			writeErr(w, 400, "المسار لازم يبدأ بـ /v1/ والجسم JSON object")
			return
		}
		if g.isOnline() {
			code, res := g.queueSend(in.Path, body)
			if code < 500 {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				jsonOut(w, map[string]any{"sent": true, "code": code, "result": json.RawMessage(validJSONOr(res))})
				return
			}
		}
		it, err := g.queueAdd(in.Path, body)
		if err != nil {
			writeErr(w, 500, "تعذر الحفظ")
			return
		}
		w.WriteHeader(202)
		jsonOut(w, map[string]any{"queued": true, "id": it.ID, "message": "مفيش إنترنت دلوقتي، الطلب اتحفظ وهيتبعت لوحده لما النت يرجع"})
	})
	g.regAPI(mux, "/api/queue/list", func(w http.ResponseWriter, r *http.Request) {
		queueMu.Lock()
		items := g.queueLoadLocked()
		queueMu.Unlock()
		if items == nil {
			items = []queueItem{}
		}
		jsonOut(w, map[string]any{"items": items})
	})
	g.regAPI(mux, "/api/queue/flush", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			writeErr(w, 405, "POST only")
			return
		}
		if !g.isOnline() {
			jsonOut(w, map[string]any{"sent": 0, "online": false})
			return
		}
		jsonOut(w, map[string]any{"sent": g.queueFlush(), "online": true})
	})
	g.regAPI(mux, "/api/queue/cancel", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID string `json:"id"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		queueMu.Lock()
		defer queueMu.Unlock()
		items := g.queueLoadLocked()
		for i := range items {
			if items[i].ID == in.ID && items[i].Status == "queued" {
				items[i].Status = "canceled"
				if g.queueSaveLocked(items) != nil {
					writeErr(w, 500, "تعذر الحفظ")
					return
				}
				jsonOut(w, map[string]any{"ok": "تم"})
				return
			}
		}
		writeErr(w, 404, "مفيش طلب منتظر بالرقم ده")
	})
}

func validJSONOr(s string) string {
	if json.Valid([]byte(s)) {
		return s
	}
	b, _ := json.Marshal(s)
	return string(b)
}

// registerStream2 exposes items 5, 15 and 29 and starts the queue worker.
func (g *Gateway) registerStream2(mux *http.ServeMux) {
	g.registerStream2Specialize(mux)
	g.registerStream2Skills(mux)
	g.registerStream2Queue(mux)
	g.startQueueWorker()
}
