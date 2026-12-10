package app

// Stream F6: replay. Inspired by keploy. Record a request and its response for
// the gateway, then replay the saved requests later and compare (regression),
// with no network: replay runs through the in-process handler and skips routes
// that would call a model provider.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

type ReplayEntry struct {
	Name       string `json:"name"`
	Method     string `json:"method"`
	Path       string `json:"path"`
	ReqBody    string `json:"req_body,omitempty"`
	Status     int    `json:"status"`
	RespBody   string `json:"resp_body"`
	RecordedAt string `json:"recorded_at"`
}

type ReplayDiff struct {
	Name   string `json:"name"`
	Result string `json:"result"` // same | different | skipped
	Why    string `json:"why,omitempty"`
}

var replayMu sync.Mutex
var replayNameRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// replay volatile keys are ignored in the comparison.
var replayVolatile = map[string]bool{"id": true, "created": true, "ts": true, "time": true, "timestamp": true, "uptime": true, "at": true}

func (g *Gateway) replayDir() string { return filepath.Join(g.P.Data(), "replay") }

// replayOffline: routes that would reach a model provider are never replayed live.
func replayOffline(path string) bool {
	for _, p := range []string{"/v1/chat/", "/v1/completions", "/v1/embeddings", "/api/replay", "/api/depsaudit",
		"/api/docslookup", "/api/websearch", "/api/accounts/check", "/api/update", "/api/modelprobe", "/api/scout",
		"/api/tools/", "/api/github", "/api/mcp"} {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

func replayNorm(b string) string {
	var v any
	if json.Unmarshal([]byte(b), &v) != nil {
		return strings.TrimSpace(b)
	}
	var strip func(any) any
	strip = func(x any) any {
		switch t := x.(type) {
		case map[string]any:
			for k, vv := range t {
				if replayVolatile[strings.ToLower(k)] {
					delete(t, k)
					continue
				}
				t[k] = strip(vv)
			}
		case []any:
			for i := range t {
				t[i] = strip(t[i])
			}
		}
		return x
	}
	out, _ := json.Marshal(strip(v))
	return string(out)
}

func (g *Gateway) ReplaySave(e ReplayEntry) error {
	if !replayNameRe.MatchString(e.Name) {
		return os.ErrInvalid
	}
	replayMu.Lock()
	defer replayMu.Unlock()
	if err := os.MkdirAll(g.replayDir(), 0o755); err != nil {
		return err
	}
	e.RecordedAt = g.fNow().Format("2006-01-02T15:04:05Z07:00")
	b, _ := json.MarshalIndent(e, "", "  ")
	return os.WriteFile(filepath.Join(g.replayDir(), e.Name+".json"), b, 0o644)
}

func (g *Gateway) ReplayList() []ReplayEntry {
	var out []ReplayEntry
	ms, _ := filepath.Glob(filepath.Join(g.replayDir(), "*.json"))
	sort.Strings(ms)
	for _, m := range ms {
		var e ReplayEntry
		if b, err := os.ReadFile(m); err == nil && json.Unmarshal(b, &e) == nil {
			out = append(out, e)
		}
	}
	return out
}

func replayExec(h http.Handler, method, path, body string) (int, string) {
	req := httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	b, _ := io.ReadAll(rec.Body)
	return rec.Code, string(b)
}

// ReplayRecord runs the request through h now and saves request plus response.
func (g *Gateway) ReplayRecord(h http.Handler, name, method, path, body string) (ReplayEntry, bool, error) {
	if replayOffline(path) {
		return ReplayEntry{}, false, nil
	}
	code, resp := replayExec(h, method, path, body)
	e := ReplayEntry{Name: name, Method: method, Path: path, ReqBody: body, Status: code, RespBody: resp}
	return e, true, g.ReplaySave(e)
}

func (g *Gateway) ReplayRun(h http.Handler) []ReplayDiff {
	defer offlineFor()() // nothing here may dial out, whatever route it is
	var out []ReplayDiff
	for _, e := range g.ReplayList() {
		if replayOffline(e.Path) {
			out = append(out, ReplayDiff{e.Name, "skipped", "المسار ده ممكن يكلم الشبكة، مش بنعيد تشغيله"})
			continue
		}
		code, resp := replayExec(h, e.Method, e.Path, e.ReqBody)
		switch {
		case code != e.Status:
			out = append(out, ReplayDiff{e.Name, "different", "الـ status كان " + itoa(e.Status) + " وبقى " + itoa(code)})
		case replayNorm(resp) != replayNorm(e.RespBody):
			out = append(out, ReplayDiff{e.Name, "different", "الرد اتغير عن المسجل"})
		default:
			out = append(out, ReplayDiff{Name: e.Name, Result: "same"})
		}
	}
	return out
}

func (g *Gateway) registerReplay(mux *http.ServeMux) {
	mux.HandleFunc("/api/replay/record", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Name, Method, Path, Body string }
		if r.Method != "POST" || json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in) != nil || in.Name == "" || !strings.HasPrefix(in.Path, "/") {
			jsonOut(w, map[string]any{"ok": false, "hint": "ابعت POST بـ JSON فيه name و path (ويفضل method و body). مثال: {\"name\":\"models\",\"path\":\"/v1/models\"}"})
			return
		}
		if in.Method == "" {
			in.Method = "GET"
		}
		if !replayNameRe.MatchString(in.Name) {
			jsonOut(w, map[string]any{"ok": false, "hint": "الاسم عربي أو إنجليزي وأرقام و - أو _ أو مسافة."})
			return
		}
		e, did, err := g.ReplayRecord(mux, in.Name, strings.ToUpper(in.Method), in.Path, in.Body)
		if !did {
			jsonOut(w, map[string]any{"ok": false, "hint": "المسار ده بيكلم الشبكة أو بيستخدم الـ replay نفسه، مش بنسجله من هنا."})
			return
		}
		if err != nil {
			jsonOut(w, map[string]any{"ok": false, "hint": "مقدرناش نحفظ التسجيل: " + err.Error()})
			return
		}
		jsonOut(w, map[string]any{"ok": true, "summary": "اتسجل " + e.Name + " (status " + itoa(e.Status) + ")", "entry": e})
	})
	mux.HandleFunc("/api/replay/run", func(w http.ResponseWriter, r *http.Request) {
		es := g.ReplayList()
		if len(es) == 0 {
			jsonOut(w, map[string]any{"ok": true, "results": []ReplayDiff{}, "hint": "مفيش تسجيلات لسه. سجل أول طلب من /api/replay/record."})
			return
		}
		res := g.ReplayRun(mux)
		bad := 0
		for _, d := range res {
			if d.Result == "different" {
				bad++
			}
		}
		jsonOut(w, map[string]any{"ok": true, "results": res, "summary": itoa(len(res)) + " طلب اتعاد، " + itoa(bad) + " اختلف."})
	})
	mux.HandleFunc("/api/replay/list", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]any{"ok": true, "entries": g.ReplayList()})
	})
}
