package app

// C30: choose the files the model is allowed to see for a project, and build the
// one text bundle that gets sent. Only files inside the project can be picked.

import (
	"net/http"
	"os"
	"sort"
	"strings"
)

const scPickMaxBytes = 120 * 1024

func scFilePickStore(g *Gateway) string { return scDataFile(g, "filepick.json") }

func (g *Gateway) scLoadPicks() map[string][]string {
	out := map[string][]string{}
	_ = readJSON(scFilePickStore(g), &out)
	return out
}

// scValidatePicks keeps only paths that exist as files inside the project.
func scValidatePicks(dir string, paths []string) (good []string, bad []string) {
	seen := map[string]bool{}
	for _, p := range paths {
		full, err := scSafeRel(dir, p)
		if err != nil {
			bad = append(bad, p)
			continue
		}
		st, err := os.Stat(full)
		if err != nil || st.IsDir() {
			bad = append(bad, p)
			continue
		}
		rel := scRelSlash(dir, full)
		if seen[rel] {
			continue
		}
		seen[rel] = true
		good = append(good, rel)
	}
	sort.Strings(good)
	return good, bad
}

// scPickBundle builds the text the model receives for the picked files.
func scPickBundle(dir string, paths []string) (string, []string, int) {
	good, bad := scValidatePicks(dir, paths)
	var sb strings.Builder
	total := 0
	var used []string
	for _, rel := range good {
		full, err := scSafeRel(dir, rel)
		if err != nil {
			continue
		}
		b, err := os.ReadFile(full)
		if err != nil {
			bad = append(bad, rel)
			continue
		}
		if total+len(b) > scPickMaxBytes {
			bad = append(bad, rel)
			continue
		}
		total += len(b)
		used = append(used, rel)
		sb.WriteString("=== ملف: " + rel + " ===\n")
		sb.Write(b)
		if len(b) == 0 || b[len(b)-1] != '\n' {
			sb.WriteString("\n")
		}
	}
	return sb.String(), bad, total
}

func (g *Gateway) handleFilePicker(w http.ResponseWriter, r *http.Request) {
	picks := g.scLoadPicks()
	proj := r.URL.Query().Get("project")
	if r.Method == "POST" {
		var in struct {
			Project string   `json:"project"`
			Paths   []string `json:"paths"`
			Clear   bool     `json:"clear"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		proj = in.Project
		dir, err := scProjectDir(g, in.Project)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		if in.Clear {
			delete(picks, in.Project)
		} else {
			good, bad := scValidatePicks(dir, in.Paths)
			if len(good) == 0 {
				out := map[string]any{"ok": false, "hint": "مفيش ملفات سليمة في الاختيار. المسارات لازم تكون جوه المشروع.", "rejected": bad}
				jsonOut(w, out)
				return
			}
			picks[in.Project] = good
		}
		if err := writeJSON(scFilePickStore(g), picks); err != nil {
			writeErr(w, 400, "مقدرتش أحفظ اختيار الملفات")
			return
		}
	}
	if proj == "" && len(picks) == 1 {
		for k := range picks {
			proj = k
		}
	}
	if proj == "" {
		var projects []string
		for k := range picks {
			projects = append(projects, k)
		}
		sort.Strings(projects)
		jsonOut(w, map[string]any{"projects": projects, "picks": picks})
		return
	}
	dir, err := scProjectDir(g, proj)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	list := picks[proj]
	bundle, bad, bytes := scPickBundle(dir, list)
	out := map[string]any{"project": proj, "paths": list, "bundle": bundle, "bytes": bytes, "rejected": bad}
	if len(list) == 0 {
		out["hint"] = "مفيش ملفات مختارة للمشروع ده. اختار ملفات وهيشوفها الموديل بس."
	}
	jsonOut(w, out)
}
