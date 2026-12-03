package app

// C19: pinned messages per project. A pin keeps one message one click away.

import (
	"net/http"
	"sort"
	"strings"
	"time"
)

type scPin struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Author string `json:"author,omitempty"`
	At     string `json:"at"`
}

func scPinsFile(g *Gateway) string { return scDataFile(g, "pins.json") }

func (g *Gateway) scLoadPins() map[string][]scPin {
	out := map[string][]scPin{}
	_ = readJSON(scPinsFile(g), &out)
	return out
}

// scPinAdd stores one pin for a project, keeping the newest 50.
func scPinAdd(all map[string][]scPin, project, text, author string, now time.Time) scPin {
	p := scPin{ID: now.Format("20060102-150405.000"), Text: strings.TrimSpace(text), Author: author, At: now.Format("2006-01-02 15:04")}
	list := append(all[project], p)
	if len(list) > 50 {
		list = list[len(list)-50:]
	}
	all[project] = list
	return p
}

// scPinRemove drops one pin by id.
func scPinRemove(all map[string][]scPin, project, id string) bool {
	list, ok := all[project]
	if !ok {
		return false
	}
	for i, p := range list {
		if p.ID == id {
			all[project] = append(list[:i], list[i+1:]...)
			return true
		}
	}
	return false
}

func (g *Gateway) handlePins(w http.ResponseWriter, r *http.Request) {
	all := g.scLoadPins()
	proj := r.URL.Query().Get("project")
	if r.Method == "POST" {
		var in struct {
			Project string `json:"project"`
			Text    string `json:"text"`
			Author  string `json:"author"`
			Delete  string `json:"delete"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		if !scValidProject(in.Project) {
			writeErr(w, 400, "اسم المشروع غير سليم")
			return
		}
		if in.Delete != "" {
			if !scPinRemove(all, in.Project, in.Delete) {
				writeErr(w, 400, "مفيش pin بالرقم ده في المشروع")
				return
			}
			if err := writeJSON(scPinsFile(g), all); err != nil {
				writeErr(w, 400, "مقدرتش أحفظ الـ pins")
				return
			}
			jsonOut(w, map[string]any{"ok": true, "message": "الـ pin اتشال", "pins": all[in.Project]})
			return
		}
		if strings.TrimSpace(in.Text) == "" {
			writeErr(w, 400, "مفيش نص يتثبت")
			return
		}
		p := scPinAdd(all, in.Project, in.Text, in.Author, g.now())
		if err := writeJSON(scPinsFile(g), all); err != nil {
			writeErr(w, 400, "مقدرتش أحفظ الـ pins")
			return
		}
		jsonOut(w, map[string]any{"ok": true, "pin": p, "pins": all[in.Project], "message": "اتثبت في المشروع " + in.Project})
		return
	}
	if proj != "" {
		if !scValidProject(proj) {
			writeErr(w, 400, "اسم المشروع غير سليم")
			return
		}
		list := all[proj]
		out := map[string]any{"project": proj, "count": len(list), "pins": list}
		if len(list) == 0 {
			out["hint"] = "مفيش رسايل مثبتة في المشروع ده."
		}
		jsonOut(w, out)
		return
	}
	var projects []string
	for p := range all {
		projects = append(projects, p)
	}
	sort.Strings(projects)
	jsonOut(w, map[string]any{"projects": projects, "all": all, "count": len(projects)})
}
