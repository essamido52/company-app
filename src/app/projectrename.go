package app

// A18 (group 2 #29): rename a project. The folder moves and every record that
// keys on the project name follows it: plan items, chat, events, checkpoints,
// the file index, pins and the budget. Nothing is dropped. A running project
// must be stopped first.

import (
	"net/http"
	"os"
)

var projectKeyedTables = []string{"plan_items", "checkpoints", "files", "symbols", "reads", "events", "chat_msgs"}

func (g *Gateway) registerProjectRename(mux *http.ServeMux) {
	g.regAPI(mux, "/api/project/rename", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			From string `json:"from"`
			To   string `json:"to"`
		}
		if !readJSONBody(w, r, &in) || !g.okProject(w, in.From) || !g.okProject(w, in.To) {
			return
		}
		if in.From == in.To {
			writeErr(w, 400, "ده نفس الاسم")
			return
		}
		src := g.projectPath(in.From)
		dst := g.projectPath(in.To)
		st, err := os.Stat(src)
		if err != nil || !st.IsDir() {
			writeErr(w, 404, "مفيش مشروع بالاسم "+in.From)
			return
		}
		if _, err := os.Stat(dst); err == nil {
			writeErr(w, 409, "في مشروع بالاسم "+in.To+" بالفعل")
			return
		}
		if e := g.engine(); e != nil {
			if s := e.State(in.From); s.Status == "running" || s.Status == "waiting" || s.Status == "paused" {
				writeErr(w, 409, "المشروع شغال دلوقتي. وقّفه الأول وبعدين غيّر الاسم.")
				return
			}
		}
		if err := os.Rename(src, dst); err != nil {
			writeErr(w, 500, "مقدرتش أغيّر اسم الفولدر: "+err.Error())
			return
		}
		if g.Mem != nil {
			for _, table := range projectKeyedTables {
				g.Mem.DB.Exec(`UPDATE `+table+` SET project=? WHERE project=?`, in.To, in.From)
			}
		}
		// pins and the budget keep their key in data/*.json
		if all := g.scLoadPins(); len(all) > 0 {
			if list, ok := all[in.From]; ok {
				delete(all, in.From)
				all[in.To] = list
				writeJSON(scPinsFile(g), all)
			}
		}
		if s := g.quotaS(); s != nil {
			s.mu.Lock()
			if rule, ok := s.rules[in.From]; ok {
				delete(s.rules, in.From)
				rule.Project = in.To
				s.rules[in.To] = rule
				s.saveLocked()
			}
			s.mu.Unlock()
		}
		g.logDecision("project", "اتغيّر اسم المشروع "+in.From+" لـ "+in.To, "طلب المستخدم من الشاشة")
		jsonOut(w, map[string]any{"ok": "اتغيّر الاسم لـ " + in.To, "from": in.From, "to": in.To})
	})
}
