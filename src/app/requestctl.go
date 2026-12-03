package app

// C18: retry and stop helpers for a request that is in flight. One place decides
// whether another attempt is worth it, and one place can stop the request.

import (
	"net/http"
	"sync"
	"time"
)

type scReqCtl struct {
	ID       string    `json:"id"`
	Status   string    `json:"status"` // running, stopping, stopped, done, failed
	Attempts int       `json:"attempts"`
	Started  time.Time `json:"started"`
	Note     string    `json:"note,omitempty"`
}

var scReqs = struct {
	mu sync.Mutex
	m  map[string]*scReqCtl
}{m: map[string]*scReqCtl{}}

func scReqBegin(id string, now time.Time) scReqCtl {
	scReqs.mu.Lock()
	defer scReqs.mu.Unlock()
	c := &scReqCtl{ID: id, Status: "running", Started: now}
	scReqs.m[id] = c
	if len(scReqs.m) > 200 {
		for k, v := range scReqs.m {
			if v.Status == "done" || v.Status == "failed" || v.Status == "stopped" {
				delete(scReqs.m, k)
			}
		}
	}
	return *c
}

func scReqStop(id string) (bool, scReqCtl) {
	scReqs.mu.Lock()
	defer scReqs.mu.Unlock()
	c, ok := scReqs.m[id]
	if !ok {
		return false, scReqCtl{}
	}
	switch c.Status {
	case "done", "failed", "stopped", "stopping":
		return false, *c
	}
	c.Status = "stopping"
	c.Note = "اتطلب الإيقاف، بيقف بعد الخطوة الحالية"
	return true, *c
}

func scReqSet(id, status, note string) scReqCtl {
	scReqs.mu.Lock()
	defer scReqs.mu.Unlock()
	c, ok := scReqs.m[id]
	if !ok {
		c = &scReqCtl{ID: id, Started: time.Now()}
		scReqs.m[id] = c
	}
	c.Status = status
	if note != "" {
		c.Note = note
	}
	return *c
}

func scReqAttempt(id string) int {
	scReqs.mu.Lock()
	defer scReqs.mu.Unlock()
	if c, ok := scReqs.m[id]; ok {
		c.Attempts++
		return c.Attempts
	}
	return 0
}

func scReqGet(id string) (scReqCtl, bool) {
	scReqs.mu.Lock()
	defer scReqs.mu.Unlock()
	c, ok := scReqs.m[id]
	if !ok {
		return scReqCtl{}, false
	}
	return *c, true
}

func scReqList() []scReqCtl {
	scReqs.mu.Lock()
	defer scReqs.mu.Unlock()
	out := make([]scReqCtl, 0, len(scReqs.m))
	for _, c := range scReqs.m {
		out = append(out, *c)
	}
	return out
}

// scRetryDecision says whether to try again after an HTTP status, and how long
// to wait. Client errors other than 408/425/429 are final.
func scRetryDecision(status, attempt int) (time.Duration, bool) {
	if attempt <= 0 {
		attempt = 1
	}
	retryable := status == 408 || status == 425 || status == 429 || status >= 500
	if !retryable {
		return 0, false
	}
	wait := time.Duration(1<<uint(attempt-1)) * time.Second
	if wait > 30*time.Second {
		wait = 30 * time.Second
	}
	return wait, attempt <= 5
}

func (g *Gateway) handleRequestState(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		list := scReqList()
		jsonOut(w, map[string]any{"count": len(list), "requests": list})
		return
	}
	c, ok := scReqGet(id)
	if !ok {
		jsonOut(w, map[string]any{"found": false, "hint": "مفيش طلب بالرقم ده دلوقتي."})
		return
	}
	jsonOut(w, map[string]any{"found": true, "request": c})
}

func (g *Gateway) handleRequestStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	var in struct {
		ID string `json:"id"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	stopped, c := scReqStop(in.ID)
	if !stopped {
		jsonOut(w, map[string]any{"ok": false, "hint": "الطلب مش شغال دلوقتي، مفيش حاجة تتوقف.", "request": c})
		return
	}
	jsonOut(w, map[string]any{"ok": true, "request": c, "message": "الإيقاف اتطلب، والطلب هيقف بعد الخطوة الحالية"})
}
