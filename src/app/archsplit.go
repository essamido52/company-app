package app

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// archsplit: تقسيم الدور بين موديل قوي بيخطط (architect) وموديل أرخص بينفذ (editor).
// بيختار الموديلين من الـ tiers الموجودة عن طريق g.candidates وg.tierOf، وبيبني الـ prompts بس.
// ما بينفذش أي طلب شبكة.

type archModel struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Tier     int    `json:"tier"`
}

type archPlan struct {
	Task            string     `json:"task"`
	Architect       *archModel `json:"architect,omitempty"`
	Editor          *archModel `json:"editor,omitempty"`
	ArchitectPrompt string     `json:"architect_prompt"`
	EditorPrompt    string     `json:"editor_prompt_template"`
	Hint            string     `json:"hint,omitempty"`
}

// archPick بتختار المعماري (أقوى tier) والمحرر (أرخص tier من الموديلات القوية المتاحة).
// لو موديل واحد بس متاح بيبقى هو الاتنين، مع تلميح.
func (g *Gateway) archPick() (arch, edit *archModel, hint string) {
	cands := g.candidates("auto") // مرتبة من الأقوى، tiers 1..3 بس
	if len(cands) == 0 {
		return nil, nil, "مفيش موديلات متاحة دلوقتي. ضيف مفتاح أو استنى لحد ما الليمت يفك."
	}
	c0 := cands[0]
	arch = &archModel{Provider: c0.Prov.ID, Model: c0.Model, Tier: g.tierOf(c0.Model)}
	best := -1
	for _, c := range cands {
		t := g.tierOf(c.Model)
		if t > best && c.Model != arch.Model {
			best = t
			edit = &archModel{Provider: c.Prov.ID, Model: c.Model, Tier: t}
		}
	}
	if edit == nil {
		cp := *arch
		edit = &cp
		hint = "موديل واحد بس متاح، فهيشتغل معماري ومحرر مع بعض."
	} else if edit.Tier <= arch.Tier {
		hint = "المحرر في نفس tier المعماري، مفيش توفير فعلي دلوقتي."
	}
	return
}

func archArchitectPrompt(task string) string {
	return "إنت المعماري (architect). مهمتك تخطط بس، متكتبش الكود كله.\n\n" +
		"المهمة:\n" + task + "\n\n" +
		"رجّع بالترتيب:\n" +
		"1) الخطة: خطوات صغيرة مرقمة، كل خطوة تعديل واحد محدد.\n" +
		"2) الملفات: كل ملف هيتعدل أو يتعمل، وفي كل ملف إيه اللي يتغير.\n" +
		"3) معايير القبول (acceptance criteria): حاجات تتفحص بوضوح، زي أمر build أو test أو سلوك ظاهر.\n" +
		"التزم بالخطة قصيرة وواضحة، والمحرر هينفذ كل خطوة لوحدها."
}

func archEditorPrompt() string {
	return "إنت المحرر (editor). نفّذ الخطوة دي بالظبط ومتزودش حاجة.\n\n" +
		"الخطوة:\n{{step}}\n\nالملف:\n{{file}}\n\n" +
		"معايير القبول:\n{{acceptance}}\n\n" +
		"رجّع التعديل بس (diff أو الملف المعدل). لو الخطوة مش واضحة، قول إيه الناقص بدل ما تخمّن."
}

func archBuildPlan(task string, arch, edit *archModel, hint string) archPlan {
	return archPlan{Task: task, Architect: arch, Editor: edit, ArchitectPrompt: archArchitectPrompt(task), EditorPrompt: archEditorPrompt(), Hint: hint}
}

var archLast sync.Map // *Gateway -> archState

type archState struct {
	At    time.Time
	Plan  archPlan
	Plans int
}

func (g *Gateway) registerArchSplit(mux *http.ServeMux) {
	mux.HandleFunc("/api/archsplit/plan", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Task string `json:"task"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		task := strings.TrimSpace(in.Task)
		if task == "" {
			writeErr(w, 400, "اكتب المهمة في حقل task.")
			return
		}
		if len(task) > 20000 {
			task = task[:20000]
		}
		a, e, hint := g.archPick()
		p := archBuildPlan(task, a, e, hint)
		n := 1
		if s, ok := archLast.Load(g); ok {
			n = s.(archState).Plans + 1
		}
		archLast.Store(g, archState{At: time.Now(), Plan: p, Plans: n})
		jsonOut(w, p)
	})
	mux.HandleFunc("/api/archsplit/status", func(w http.ResponseWriter, r *http.Request) {
		a, e, hint := g.archPick()
		arch, edit := archModel{}, archModel{} // empty home: stable shape, never null
		if a != nil {
			arch = *a
		}
		if e != nil {
			edit = *e
		}
		out := map[string]any{"architect": arch, "editor": edit}
		if hint != "" {
			out["hint"] = hint
		}
		if s, ok := archLast.Load(g); ok {
			st := s.(archState)
			out["plans"] = st.Plans
			out["last_plan_at"] = st.At.Format(time.RFC3339)
			out["last_task"] = st.Plan.Task
		} else {
			out["note"] = fmt.Sprintf("لسه مفيش plan اتعمل. ابعت task على /api/archsplit/plan.")
		}
		jsonOut(w, out)
	})
}
