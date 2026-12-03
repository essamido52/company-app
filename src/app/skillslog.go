package app

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Stream 2, item 15: model skills log. Each entry says what a model was seen to do well or badly.
// Entries are written by the user/app (/api/skills/log) or derived from recorded specialization
// outcomes (/api/skills/derive), never invented.

var skillsLogMu sync.Mutex

type skillEntry struct {
	Time   string `json:"time"`
	Model  string `json:"model"`
	Skill  string `json:"skill"`
	Level  string `json:"level"` // good | weak
	Note   string `json:"note,omitempty"`
	Source string `json:"source"` // manual | derived
}

func (g *Gateway) skillsPath() string { return filepath.Join(g.P.Data(), "skillslog.jsonl") }

func (g *Gateway) skillsLoad() []skillEntry {
	skillsLogMu.Lock()
	defer skillsLogMu.Unlock()
	return g.skillsLoadLocked()
}

func (g *Gateway) skillsLoadLocked() []skillEntry {
	f, err := os.Open(g.skillsPath())
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []skillEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<16), 1<<20)
	for sc.Scan() {
		var e skillEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.Model != "" {
			out = append(out, e)
		}
	}
	return out
}

func (g *Gateway) skillsAppend(es ...skillEntry) error {
	skillsLogMu.Lock()
	defer skillsLogMu.Unlock()
	if _, err := os.Stat(g.P.Data()); err != nil {
		return err // never recreate a data dir that was removed (test cleanup, uninstall)
	}
	f, err := os.OpenFile(g.skillsPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	for _, e := range es {
		b, _ := json.Marshal(e)
		if _, err := f.Write(append(b, '\n')); err != nil {
			return err
		}
	}
	return nil
}

func (g *Gateway) registerStream2Skills(mux *http.ServeMux) {
	g.regAPI(mux, "/api/skills/log", func(w http.ResponseWriter, r *http.Request) {
		var in skillEntry
		if !readJSONBody(w, r, &in) {
			return
		}
		in.Model, in.Skill = strings.TrimSpace(in.Model), strings.TrimSpace(strings.ToLower(in.Skill))
		if in.Model == "" || in.Skill == "" || len(in.Model) > 200 || len(in.Skill) > 80 || len(in.Note) > 500 {
			writeErr(w, 400, "لازم موديل ومهارة (والملاحظة أقل من 500 حرف)")
			return
		}
		if in.Level == "" {
			in.Level = "good"
		}
		if in.Level != "good" && in.Level != "weak" {
			writeErr(w, 400, "المستوى good أو weak")
			return
		}
		in.Source, in.Time = "manual", g.now().Format(time.RFC3339)
		if err := g.skillsAppend(in); err != nil {
			writeErr(w, 500, "تعذر الحفظ")
			return
		}
		jsonOut(w, map[string]any{"ok": "تم"})
	})
	// derive: for every task type, a model with >=5 recorded outcomes and >=80% success is logged
	// as good, <=30% as weak. Already-logged derived (model, skill, level) triples are skipped.
	g.regAPI(mux, "/api/skills/derive", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			writeErr(w, 405, "POST only")
			return
		}
		seen := map[string]bool{}
		for _, e := range g.skillsLoad() {
			if e.Source == "derived" {
				seen[e.Model+"|"+e.Skill+"|"+e.Level] = true
			}
		}
		by := map[string][]specEvent{}
		for _, e := range g.specLoad() {
			by[e.Type] = append(by[e.Type], e)
		}
		var add []skillEntry
		types := make([]string, 0, len(by))
		for t := range by {
			types = append(types, t)
		}
		sort.Strings(types)
		for _, t := range types {
			for _, k := range rankEvents(by[t]) {
				if k.N < 5 {
					continue
				}
				rate := float64(k.OK) / float64(k.N)
				lvl := ""
				if rate >= 0.8 {
					lvl = "good"
				} else if rate <= 0.3 {
					lvl = "weak"
				}
				if lvl == "" || seen[k.Model+"|"+t+"|"+lvl] {
					continue
				}
				add = append(add, skillEntry{Time: g.now().Format(time.RFC3339), Model: k.Model, Skill: t, Level: lvl, Source: "derived",
					Note: s2itoa(k.OK) + "/" + s2itoa(k.N) + " نجاح"})
			}
		}
		if len(add) > 0 {
			if err := g.skillsAppend(add...); err != nil {
				writeErr(w, 500, "تعذر الحفظ")
				return
			}
		}
		if add == nil {
			add = []skillEntry{}
		}
		jsonOut(w, map[string]any{"added": add})
	})
	g.regAPI(mux, "/api/skills/derived", func(w http.ResponseWriter, r *http.Request) {
		model := r.URL.Query().Get("model")
		items := []skillEntry{}
		bySkill := map[string]map[string]int{}
		for _, e := range g.skillsLoad() {
			if model != "" && e.Model != model {
				continue
			}
			items = append(items, e)
			if bySkill[e.Model] == nil {
				bySkill[e.Model] = map[string]int{}
			}
			if e.Level == "good" {
				bySkill[e.Model][e.Skill]++
			} else {
				bySkill[e.Model][e.Skill]--
			}
		}
		jsonOut(w, map[string]any{"items": items, "net": bySkill})
	})
}

func s2itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
