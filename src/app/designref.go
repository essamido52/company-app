package app

// A37: design references the program learns from, and a rule that it never copies one.
//
// A reference is what the owner (or the program, on the owner's say) keeps about a design: its
// level, its motion, its animation, its ideas, and optionally the reference's own code or
// markup. The builder is shown the LESSONS, never the raw sample, so there is nothing ready
// to paste. The sample is kept only so a file the builder writes can be compared to it: a file
// that reproduces a reference line for line is refused, with the reason, and the builder is
// told to design its own. Nothing is deleted: a reference is retired and kept with its date.
// Project skeletons (app/templates.go, C11) are a different feature and are untouched.

import (
	"crypto/sha1"
	"encoding/hex"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	drMaxSample  = 200 << 10 // bytes kept for the comparison
	drMaxLesson  = 1500      // chars of one lesson shown to the builder
	drMaxContext = 3500      // chars of all lessons in one prompt
	drMinLine    = 12        // a line shorter than this says nothing about copying
	drRun        = 8         // this many significant lines in a row, identical, is a copy
	drShare      = 60        // or this percent of the reference's significant lines
	drMinLines   = 10        // a reference with fewer significant lines is judged by the run only
)

type designRef struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Source    string `json:"source,omitempty"` // where the owner found it: a note or an address
	Level     string `json:"level,omitempty"`
	Motion    string `json:"motion,omitempty"`
	Animation string `json:"animation,omitempty"`
	Ideas     string `json:"ideas,omitempty"`
	Sample    string `json:"sample,omitempty"` // kept for the copy check only, never sent to a model
	AddedAt   string `json:"added_at"`
	RetiredAt string `json:"retired_at,omitempty"`
}

type designStore struct {
	Refs []designRef `json:"refs"`
}

var drMu sync.Mutex

func (g *Gateway) drPath() string { return filepath.Join(g.P.Data(), "designrefs.json") }

func (g *Gateway) drLoad() designStore {
	var st designStore
	readJSON(g.drPath(), &st)
	return st
}

// drLines turns text into its significant lines: trimmed, lower case, spaces collapsed.
func drLines(s string) []string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		l = strings.ToLower(strings.Join(strings.Fields(l), " "))
		if len([]rune(l)) >= drMinLine {
			out = append(out, l)
		}
	}
	return out
}

func drHash(l string) string {
	h := sha1.Sum([]byte(l))
	return hex.EncodeToString(h[:6])
}

// drCompare says whether content reproduces the sample: a long identical run, or most of it.
func drCompare(sample, content string) (copied bool, run int, pct int) {
	ref, got := drLines(sample), drLines(content)
	if len(ref) == 0 || len(got) == 0 {
		return false, 0, 0
	}
	in := map[string]int{}
	for _, l := range ref {
		in[drHash(l)]++
	}
	hit, cur := 0, 0
	seen := map[string]bool{}
	for _, l := range got {
		h := drHash(l)
		if in[h] > 0 {
			cur++
			if cur > run {
				run = cur
			}
			if !seen[h] {
				seen[h] = true
				hit++
			}
		} else {
			cur = 0
		}
	}
	uniq := 0
	for range in {
		uniq++
	}
	pct = hit * 100 / max(uniq, 1)
	if run >= drRun {
		return true, run, pct
	}
	return len(ref) >= drMinLines && pct >= drShare, run, pct
}

// designCopyRefusal is the write gate: it returns a reason when the file copies a live reference.
func (g *Gateway) designCopyRefusal(path, content string) string {
	drMu.Lock()
	st := g.drLoad()
	drMu.Unlock()
	for _, r := range st.Refs {
		if r.RetiredAt != "" || r.Sample == "" {
			continue
		}
		if c, run, pct := drCompare(r.Sample, content); c {
			return "الملف " + path + " نسخ مرجع التصميم «" + r.Name + "» حرفيًا (" + itoa(run) + " سطر ورا بعض، " + itoa(pct) + "% من المرجع). النسخ ممنوع: صمم بتاعك واتعلم من الدروس بس"
		}
	}
	return ""
}

// designContext is what the builder is shown: the lessons of the live references, never a sample.
func (g *Gateway) designContext() string {
	drMu.Lock()
	st := g.drLoad()
	drMu.Unlock()
	var b strings.Builder
	n := 0
	for _, r := range st.Refs {
		if r.RetiredAt != "" {
			continue
		}
		var part []string
		for _, kv := range [][2]string{{"المستوى", r.Level}, {"الحركات", r.Motion}, {"الأنيميشن", r.Animation}, {"أفكار", r.Ideas}} {
			if v := strings.TrimSpace(kv[1]); v != "" {
				part = append(part, kv[0]+": "+trunc(v, drMaxLesson))
			}
		}
		if len(part) == 0 {
			continue
		}
		line := "- " + r.Name + " | " + strings.Join(part, " | ") + "\n"
		if b.Len()+len(line) > drMaxContext {
			break
		}
		b.WriteString(line)
		n++
	}
	if n == 0 {
		return ""
	}
	return "\nمراجع تصميم تتعلم منها (مستوى، حركات، أنيميشن، أفكار). ممنوع تنسخ منها ملف أو كود أو نص حرفيًا: صمم بتاعك بخيالك، والنسخ الحرفي بيترفض:\n" + b.String()
}

func (g *Gateway) registerDesignRefs(mux *http.ServeMux) {
	g.regAPI(mux, "/api/designrefs", func(w http.ResponseWriter, r *http.Request) {
		drMu.Lock()
		st := g.drLoad()
		drMu.Unlock()
		out := []map[string]any{}
		for _, x := range st.Refs {
			out = append(out, map[string]any{"id": x.ID, "name": x.Name, "source": x.Source, "level": x.Level, "motion": x.Motion,
				"animation": x.Animation, "ideas": x.Ideas, "has_sample": x.Sample != "", "sample_lines": len(drLines(x.Sample)), "added_at": x.AddedAt, "retired_at": x.RetiredAt})
		}
		jsonOut(w, map[string]any{"refs": out, "note": "البرنامج بيشوف الدروس بس (مستوى، حركات، أنيميشن، أفكار)، مش العينة نفسها. العينة بتتحفظ للمقارنة بس: أي ملف بيكتبه ينسخها حرفيًا بيترفض. مفيش حاجة بتتمسح: المرجع بيتوقف وبيفضل محفوظ بتاريخه"})
	})
	g.regAPI(mux, "/api/designrefs/add", func(w http.ResponseWriter, r *http.Request) {
		var in designRef
		if !readJSONBody(w, r, &in) {
			return
		}
		in.Name = strings.TrimSpace(in.Name)
		if in.Name == "" || len(in.Name) > 120 {
			writeErr(w, 400, "اكتب اسم للمرجع (لحد ١٢٠ حرف)")
			return
		}
		if strings.TrimSpace(in.Level+in.Motion+in.Animation+in.Ideas) == "" {
			writeErr(w, 400, "اكتب درس واحد على الأقل (المستوى أو الحركات أو الأنيميشن أو الأفكار): ده اللي البرنامج بيتعلم منه")
			return
		}
		if len(in.Sample) > drMaxSample {
			writeErr(w, 400, "العينة كبيرة أوي للمقارنة (أقصى ٢٠٠ كيلوبايت)")
			return
		}
		drMu.Lock()
		defer drMu.Unlock()
		st := g.drLoad()
		h := sha1.Sum([]byte(in.Name + time.Now().String()))
		in.ID = hex.EncodeToString(h[:6])
		in.AddedAt, in.RetiredAt = time.Now().Format("2006-01-02 15:04:05"), ""
		st.Refs = append(st.Refs, in)
		if err := writeJSON(g.drPath(), st); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		jsonOut(w, map[string]any{"ok": true, "id": in.ID, "sample_lines": len(drLines(in.Sample))})
	})
	g.regAPI(mux, "/api/designrefs/retire", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID string `json:"id"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		drMu.Lock()
		defer drMu.Unlock()
		st := g.drLoad()
		for i := range st.Refs {
			if st.Refs[i].ID == in.ID {
				if st.Refs[i].RetiredAt == "" {
					st.Refs[i].RetiredAt = time.Now().Format("2006-01-02 15:04:05")
				}
				writeJSON(g.drPath(), st)
				jsonOut(w, map[string]any{"ok": true, "retired_at": st.Refs[i].RetiredAt})
				return
			}
		}
		writeErr(w, 404, "المرجع مش موجود")
	})
	// what the write gate would say about a piece of text, without writing anything
	g.regAPI(mux, "/api/designrefs/check", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		why := g.designCopyRefusal(in.Path, in.Content)
		jsonOut(w, map[string]any{"refused": why != "", "reason": why})
	})
}

var _ = sort.Strings
