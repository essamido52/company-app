package app

// Stream F7: teamroles. Inspired by CrewAI. Each project can define a team in
// projects/<name>/team.json: roles with a name, a duty and a model tier. This
// file reads and validates them and orders tasks by role dependencies. It does
// not touch engine.go; the integrator can call TeamPlan from wherever it wants.

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type TeamRole struct {
	Name      string   `json:"name"`
	Duty      string   `json:"duty"`
	Tier      int      `json:"tier"`
	DependsOn []string `json:"depends_on,omitempty"`
}

type TeamTask struct {
	Title string `json:"title"`
	Role  string `json:"role"`
}

type TeamFile struct {
	Roles []TeamRole `json:"roles"`
	Tasks []TeamTask `json:"tasks,omitempty"`
}

type TeamPlanOut struct {
	RoleOrder []string   `json:"role_order"`
	Tasks     []TeamTask `json:"tasks"`
	Problems  []string   `json:"problems"`
}

// Role names are typed by the owner, so Arabic letters are allowed here the same
// as Latin ones: an Arabic role name is a name, not a validation error.
var teamNameRe = regexp.MustCompile(`^[\p{Arabic}A-Za-z0-9_\- ]{1,40}$`)

func (g *Gateway) teamPath(project string) string {
	return filepath.Join(g.projectDir(project), "team.json")
}

// TeamValidate reports problems in Egyptian Arabic. Tier is 1 (strongest) to 9, like the tier table.
func TeamValidate(t TeamFile) []string {
	var pr []string
	seen := map[string]bool{}
	for _, r := range t.Roles {
		switch {
		case !teamNameRe.MatchString(r.Name):
			pr = append(pr, "اسم الدور \""+r.Name+"\" مش سليم (حروف وأرقام ومسافة وشرطة، لحد 40)")
		case seen[r.Name]:
			pr = append(pr, "الدور "+r.Name+" متكرر")
		}
		seen[r.Name] = true
		if strings.TrimSpace(r.Duty) == "" {
			pr = append(pr, "الدور "+r.Name+" من غير مسؤولية (duty)")
		}
		if r.Tier < 1 || r.Tier > 9 {
			pr = append(pr, "الدور "+r.Name+": الـ tier لازم يبقى من 1 لـ 9")
		}
	}
	for _, r := range t.Roles {
		for _, d := range r.DependsOn {
			if !seen[d] {
				pr = append(pr, "الدور "+r.Name+" معتمد على دور مش موجود: "+d)
			}
		}
	}
	for _, k := range t.Tasks {
		if !seen[k.Role] {
			pr = append(pr, "المهمة \""+k.Title+"\" ليها دور مش موجود: "+k.Role)
		}
	}
	return pr
}

// TeamPlan orders roles by dependencies (stable by file order) and tasks by role order.
func TeamPlan(t TeamFile) TeamPlanOut {
	out := TeamPlanOut{RoleOrder: []string{}, Tasks: []TeamTask{}, Problems: TeamValidate(t)}
	done := map[string]bool{}
	left := append([]TeamRole{}, t.Roles...)
	for len(left) > 0 {
		progressed := false
		var rest []TeamRole
		for _, r := range left {
			ok := true
			for _, d := range r.DependsOn {
				if !done[d] {
					ok = false
				}
			}
			if ok {
				out.RoleOrder = append(out.RoleOrder, r.Name)
				done[r.Name] = true
				progressed = true
			} else {
				rest = append(rest, r)
			}
		}
		if !progressed {
			var names []string
			for _, r := range rest {
				names = append(names, r.Name)
			}
			out.Problems = append(out.Problems, "في اعتماد دائري أو دور ناقص بين: "+strings.Join(names, ", "))
			for _, r := range rest {
				out.RoleOrder = append(out.RoleOrder, r.Name)
			}
			break
		}
		left = rest
	}
	idx := map[string]int{}
	for i, n := range out.RoleOrder {
		idx[n] = i
	}
	out.Tasks = append(out.Tasks, t.Tasks...)
	sort.SliceStable(out.Tasks, func(i, j int) bool {
		a, aok := idx[out.Tasks[i].Role]
		b, bok := idx[out.Tasks[j].Role]
		if aok != bok {
			return aok
		}
		return a < b
	})
	return out
}

func (g *Gateway) TeamLoad(project string) (TeamFile, bool, error) {
	var t TeamFile
	b, err := os.ReadFile(g.teamPath(project))
	if os.IsNotExist(err) {
		return t, false, nil
	}
	if err != nil {
		return t, false, err
	}
	return t, true, json.Unmarshal(b, &t)
}

func (g *Gateway) registerTeamroles(mux *http.ServeMux) {
	mux.HandleFunc("/api/teamroles", func(w http.ResponseWriter, r *http.Request) {
		p, _, ok := g.fProject(w, r)
		if !ok {
			return
		}
		if r.Method == "POST" {
			var t TeamFile
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&t); err != nil {
				jsonOut(w, map[string]any{"ok": false, "hint": "الـ JSON مش مفهوم. الشكل: {\"roles\":[{\"name\":\"...\",\"duty\":\"...\",\"tier\":2}],\"tasks\":[...]}"})
				return
			}
			if pr := TeamValidate(t); len(pr) > 0 {
				jsonOut(w, map[string]any{"ok": false, "hint": "في حاجات محتاجة تتظبط قبل الحفظ.", "problems": pr})
				return
			}
			b, _ := json.MarshalIndent(t, "", "  ")
			if err := os.WriteFile(g.teamPath(p), b, 0o644); err != nil {
				jsonOut(w, map[string]any{"ok": false, "hint": "مقدرناش نحفظ الملف: " + err.Error()})
				return
			}
			jsonOut(w, map[string]any{"ok": true, "summary": "اتحفظ فريق المشروع (" + itoa(len(t.Roles)) + " أدوار).", "plan": TeamPlan(t)})
			return
		}
		t, found, err := g.TeamLoad(p)
		if err != nil {
			jsonOut(w, map[string]any{"ok": false, "hint": "ملف team.json مش مقروء (" + err.Error() + "). صلّح الـ JSON أو ابعت POST بنسخة جديدة."})
			return
		}
		if !found {
			jsonOut(w, map[string]any{"ok": true, "found": false, "hint": "المشروع ده معندوش فريق لسه. ابعت POST بالأدوار (name, duty, tier) وهنحفظه في team.json."})
			return
		}
		jsonOut(w, map[string]any{"ok": true, "found": true, "team": t, "plan": TeamPlan(t)})
	})
}
