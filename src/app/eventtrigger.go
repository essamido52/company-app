package app

// H3: event triggers that start a project run. Off by default, de-duplicated
// (same event within 60 seconds runs once), every decision logged to
// data/triggers.jsonl. Local only: nothing here opens a network connection.

import (
	"encoding/json"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type etTrigger struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`    // file_change, git_push, webhook, check_fail
	Match   string `json:"match"`   // glob for file_change, hook name for webhook, check name for check_fail, branch glob for git_push
	Project string `json:"project"` // team/project the run starts on
	Task    string `json:"task,omitempty"`
	Enabled bool   `json:"enabled"`
}

var etKinds = map[string]bool{"file_change": true, "git_push": true, "webhook": true, "check_fail": true}
var etIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

const etDedupeWindow = 60 * time.Second

var (
	etMu   sync.Mutex
	etSeen = map[string]time.Time{}
	// etRunner starts the run for a fired trigger. Swapped in tests.
	// Assigned in init, not in the var block: the engine calls back into etFire
	// (check_fail), and a var initializer here would close an initialization cycle.
	etRunner func(g *Gateway, t etTrigger) string
)

func init() {
	etRunner = func(g *Gateway, t etTrigger) string {
		e := g.engine()
		if e.Busy() {
			return "المشروع " + t.Project + " شغال دلوقتي، الحدث اتسجل ومشغلش دورة جديدة"
		}
		if err := e.Start(t.Project); err != nil {
			return "مقدرتش أبدأ تشغيل " + t.Project + ": " + err.Error()
		}
		return "بدأت دورة شغل على " + t.Project
	}
}

func (g *Gateway) etPath() string { return filepath.Join(g.P.Data(), "triggers.json") }
func (g *Gateway) etLogPath() string {
	return filepath.Join(g.P.Data(), "triggers.jsonl")
}

func (g *Gateway) etLoad() []etTrigger {
	var f struct {
		Triggers []etTrigger `json:"triggers"`
	}
	if readJSON(g.etPath(), &f) != nil {
		return nil
	}
	return f.Triggers
}

func (g *Gateway) etNow() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

func (g *Gateway) etLog(rec map[string]any) {
	rec["ts"] = g.etNow().Format(time.RFC3339)
	b, _ := json.Marshal(rec)
	_ = os.MkdirAll(g.P.Data(), 0o755)
	f, err := os.OpenFile(g.etLogPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(b, '\n'))
}

func etValidate(t etTrigger) string {
	switch {
	case !etIDRe.MatchString(t.ID):
		return "الـ id لازم حروف إنجليزي وأرقام وشرطة (لحد 40)"
	case !etKinds[t.Kind]:
		return "النوع لازم يكون واحد من: file_change, git_push, webhook, check_fail"
	case strings.TrimSpace(t.Match) == "":
		return "محتاج match (glob للملفات أو اسم الـ webhook/الفحص)"
	case !scValidProject(t.Project):
		return "اسم المشروع غير سليم (حروف إنجليزي وأرقام وشرطة بس)"
	}
	if t.Kind == "file_change" || t.Kind == "git_push" {
		if _, err := path.Match(t.Match, "x"); err != nil {
			return "الـ glob مش سليم"
		}
	}
	return ""
}

func etMatches(t etTrigger, kind, key string) bool {
	if t.Kind != kind {
		return false
	}
	if kind == "file_change" || kind == "git_push" {
		key = filepath.ToSlash(key)
		if ok, _ := path.Match(t.Match, key); ok {
			return true
		}
		ok, _ := path.Match(t.Match, path.Base(key))
		return ok
	}
	return t.Match == key
}

// etFire handles one event. Returns one result row per matching trigger.
func (g *Gateway) etFire(kind, key string) []map[string]any {
	now := g.etNow()
	var out []map[string]any
	for _, t := range g.etLoad() {
		if !etMatches(t, kind, key) {
			continue
		}
		row := map[string]any{"id": t.ID}
		switch {
		case !t.Enabled:
			row["state"], row["note"] = "skipped", "المشغّل متوقف. فعّله لما تحب."
		default:
			dk := g.P.Root + "|" + t.ID + "|" + kind + "|" + key
			etMu.Lock()
			last, dup := etSeen[dk]
			dup = dup && now.Sub(last) < etDedupeWindow && now.Sub(last) >= 0
			if !dup {
				etSeen[dk] = now
			}
			etMu.Unlock()
			if dup {
				row["state"], row["note"] = "duplicate", "نفس الحدث اتنفذ من أقل من 60 ثانية، اتخطى."
			} else {
				row["state"], row["note"] = "ran", etRunner(g, t)
			}
		}
		g.etLog(map[string]any{"trigger": t.ID, "kind": kind, "key": key, "state": row["state"], "note": row["note"]})
		out = append(out, row)
	}
	return out
}

func (g *Gateway) registerEventTrigger(mux *http.ServeMux) {
	g.regAPI(mux, "/api/triggers", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			ts := g.etLoad()
			if len(ts) == 0 {
				sdHint(w, "مفيش مشغّلات لسه. أي مشغّل جديد بيتعمل متوقف لحد ما تفعّله.", map[string]any{"triggers": []any{}})
				return
			}
			jsonOut(w, map[string]any{"ok": true, "count": len(ts), "triggers": ts})
		case http.MethodPost:
			var in etTrigger
			if sdDecode(r, &in) != nil {
				writeErr(w, 400, "الطلب مش JSON سليم")
				return
			}
			if msg := etValidate(in); msg != "" {
				writeErr(w, 400, msg)
				return
			}
			ts := g.etLoad()
			updated := false
			for i := range ts {
				if ts[i].ID == in.ID {
					ts[i], updated = in, true
				}
			}
			if !updated {
				in.Enabled = false // new triggers always start off
				ts = append(ts, in)
			}
			sort.Slice(ts, func(i, j int) bool { return ts[i].ID < ts[j].ID })
			if writeJSON(g.etPath(), map[string]any{"triggers": ts}) != nil {
				writeErr(w, 500, "مقدرتش أحفظ")
				return
			}
			jsonOut(w, map[string]any{"ok": true, "updated": updated, "enabled": in.Enabled})
		case http.MethodDelete:
			id := r.URL.Query().Get("id")
			ts := g.etLoad()
			var keep []etTrigger
			for _, t := range ts {
				if t.ID != id {
					keep = append(keep, t)
				}
			}
			if len(keep) == len(ts) {
				writeErr(w, 404, "المشغّل ده مش موجود")
				return
			}
			if writeJSON(g.etPath(), map[string]any{"triggers": keep}) != nil {
				writeErr(w, 500, "مقدرتش أحفظ")
				return
			}
			jsonOut(w, map[string]any{"ok": true})
		default:
			writeErr(w, 405, "GET أو POST أو DELETE بس")
		}
	})
	g.regAPI(mux, "/api/triggers/fire", func(w http.ResponseWriter, r *http.Request) {
		if !sdPost(w, r) {
			return
		}
		var in struct {
			Kind string `json:"kind"`
			Key  string `json:"key"`
		}
		if sdDecode(r, &in) != nil || !etKinds[in.Kind] {
			writeErr(w, 400, "محتاج kind سليم وkey")
			return
		}
		res := g.etFire(in.Kind, in.Key)
		if len(res) == 0 {
			sdHint(w, "مفيش مشغّل مطابق للحدث ده.", map[string]any{"results": []any{}})
			return
		}
		jsonOut(w, map[string]any{"ok": true, "results": res})
	})
}
