package app

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// stuckdetect: كاشف الحلقات. دالة خالصة بتاخد سلسلة خطوات المهمة وترجع verdict.
// ما بتعملش أي شبكة ولا I/O.

const (
	stuckRepeatLimit = 4 // نفس الفعل ونفس الهدف ورا بعض
	stuckErrorLimit  = 3 // نفس الخطأ بالظبط ورا بعض
)

type stuckStep struct {
	Action string `json:"action"`
	Target string `json:"target"`
	Error  string `json:"error,omitempty"`
}

type stuckVerdict struct {
	Verdict    string `json:"verdict"`    // "ok" | "stuck"
	Kind       string `json:"kind"`       // "" | "repeat" | "error"
	Reason     string `json:"reason"`     // سبب مقروء
	Suggestion string `json:"suggestion"` // "stop" | "change_approach" | ""
	Count      int    `json:"count"`
	Steps      int    `json:"steps"`
}

func stuckNorm(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// detectStuck بتدوّر على (أ) 4 خطوات ورا بعض بنفس الفعل والهدف، (ب) 3 أخطاء متطابقة ورا بعض.
// لو الاتنين موجودين، تكرار الخطأ بياخد الأولوية لأنه أقوى دليل.
func detectStuck(steps []stuckStep) stuckVerdict {
	v := stuckVerdict{Verdict: "ok", Steps: len(steps), Reason: "مفيش حلقة ظاهرة لحد دلوقتي."}
	runE, runR := 0, 0
	for i, s := range steps {
		if i > 0 && stuckNorm(s.Action) != "" && stuckNorm(s.Action) == stuckNorm(steps[i-1].Action) && stuckNorm(s.Target) == stuckNorm(steps[i-1].Target) {
			runR++
		} else {
			runR = 1
		}
		if e := stuckNorm(s.Error); e != "" && i > 0 && e == stuckNorm(steps[i-1].Error) {
			runE++
		} else if e != "" {
			runE = 1
		} else {
			runE = 0
		}
		if runE >= stuckErrorLimit && v.Kind != "error" {
			v = stuckVerdict{Verdict: "stuck", Kind: "error", Count: runE, Steps: len(steps),
				Reason:     fmt.Sprintf("نفس الخطأ اتكرر %d مرات ورا بعض عند الخطوة %d: %s", runE, i+1, strings.TrimSpace(s.Error)),
				Suggestion: "change_approach"}
		} else if v.Kind == "error" && runE > v.Count && runE >= stuckErrorLimit {
			v.Count = runE
			v.Reason = fmt.Sprintf("نفس الخطأ اتكرر %d مرات ورا بعض: %s", runE, strings.TrimSpace(s.Error))
		}
		if runR >= stuckRepeatLimit && v.Kind == "" {
			v = stuckVerdict{Verdict: "stuck", Kind: "repeat", Count: runR, Steps: len(steps),
				Reason:     fmt.Sprintf("نفس الفعل \"%s\" على نفس الهدف \"%s\" اتكرر %d مرات ورا بعض.", s.Action, s.Target, runR),
				Suggestion: "change_approach"}
		} else if v.Kind == "repeat" && runR > v.Count {
			v.Count = runR
			v.Reason = fmt.Sprintf("نفس الفعل \"%s\" على نفس الهدف \"%s\" اتكرر %d مرات ورا بعض.", s.Action, s.Target, runR)
		}
	}
	// لو الحلقة كملت لحد 2x الحد، الأفضل توقف المهمة بدل تغيير الأسلوب
	if v.Verdict == "stuck" {
		lim := stuckRepeatLimit
		if v.Kind == "error" {
			lim = stuckErrorLimit
		}
		if v.Count >= lim*2 {
			v.Suggestion = "stop"
		}
	}
	return v
}

var stuckLast sync.Map // *Gateway -> stuckLastState

type stuckLastState struct {
	At      time.Time
	Verdict stuckVerdict
	Checks  int
}

func (g *Gateway) registerStuckDetect(mux *http.ServeMux) {
	mux.HandleFunc("/api/stuck/check", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Steps []stuckStep `json:"steps"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		if len(in.Steps) > 5000 {
			in.Steps = in.Steps[len(in.Steps)-5000:]
		}
		v := detectStuck(in.Steps)
		n := 1
		if p, ok := stuckLast.Load(g); ok {
			n = p.(stuckLastState).Checks + 1
		}
		stuckLast.Store(g, stuckLastState{At: time.Now(), Verdict: v, Checks: n})
		jsonOut(w, v)
	})
	mux.HandleFunc("/api/stuck/status", func(w http.ResponseWriter, r *http.Request) {
		out := map[string]any{"enabled": true, "repeat_limit": stuckRepeatLimit, "error_limit": stuckErrorLimit}
		if p, ok := stuckLast.Load(g); ok {
			st := p.(stuckLastState)
			out["checks"] = st.Checks
			out["last_check"] = st.At.Format(time.RFC3339)
			out["last_verdict"] = st.Verdict
		} else {
			out["hint"] = "لسه مفيش فحص اتعمل. ابعت steps على /api/stuck/check."
		}
		jsonOut(w, out)
	})
}
