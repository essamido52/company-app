package app

// Wiring for the H stream: the permission and auto-approve checks have to run in
// the real execution path, not only behind their HTTP routes. Everything here is
// additive: with no roles.json and no autoapprove.json the answer is a neutral
// allow, so the engine behaves exactly as before until Mo configures them.

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// hRoleID maps the engine's Arabic role names to the role ids roles.json uses.
func hRoleID(role string) string {
	switch strings.TrimSpace(role) {
	case "المراجع", "الناقد":
		return "reviewer"
	case "المشرف":
		return "editor"
	case "فريق البناء", "المدير":
		return "builder"
	case "الفحوصات":
		return "tester"
	}
	return "builder"
}

// gateAction answers "may this role do this action on this path right now".
func (g *Gateway) gateAction(role, action, path string, files int) (bool, string) {
	f, found, err := g.rpLoad()
	if err != nil || !found {
		return true, ""
	}
	d := RoleCheck(f, found, hRoleID(role), action, path, files)
	return d.Allow, d.Reason
}

// autoOK answers the auto-approve question for one action kind. With no config
// file everything stays manual exactly as before this feature existed, and the
// caller keeps its old behaviour.
func (g *Gateway) autoOK(kind, detail string, files int) (bool, string, bool) {
	c, found, err := g.aaLoad()
	if err != nil || !found {
		return true, "", false
	}
	d := AutoApproveCheck(c, kind, detail, files)
	return d.Auto, d.Reason, true
}

// writeGate is the one check the engine calls before it writes a model file.
func (g *Gateway) writeGate(role, path string, files int) (bool, string) {
	if ok, why := g.gateAction(role, "write", path, files); !ok {
		return false, why
	}
	if ok, why, configured := g.autoOK("write_file", path, files); configured && !ok {
		return false, why
	}
	return true, ""
}

// fireCheckFail tells the event triggers that a check failed for a project.
func (g *Gateway) fireCheckFail(project string, item int, detail string) {
	if g == nil {
		return
	}
	g.etFire("check_fail", project)
}

// ---- file watcher + git hook for the event triggers ----

var hWatchOnce sync.Once

// startTriggerWatch runs one background loop per process: it notices project
// files that changed since the last scan and fires file_change, and it notices a
// new commit on the project's branch and fires git_push. Nothing is sent
// anywhere; the triggers themselves decide what to do, and they start disabled.
func (g *Gateway) startTriggerWatch() {
	hWatchOnce.Do(func() {
		go func() {
			seen := map[string]time.Time{}
			refs := map[string]time.Time{}
			for {
				time.Sleep(5 * time.Second)
				if len(g.etLoad()) == 0 {
					continue // nothing configured, stay quiet
				}
				projects, err := os.ReadDir(filepath.Join(g.P.Root, "projects"))
				if err != nil {
					continue
				}
				for _, p := range projects {
					if !p.IsDir() {
						continue
					}
					root := filepath.Join(g.P.Root, "projects", p.Name())
					filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
						if info != nil && scLinkType(info.Mode()) { // never read through a symlink or junction
							return nil
						}
						if err != nil || info == nil || info.IsDir() {
							return nil
						}
						rel, _ := filepath.Rel(root, path)
						if strings.HasPrefix(filepath.ToSlash(rel), ".git/") {
							return nil
						}
						key := p.Name() + "/" + filepath.ToSlash(rel)
						if prev, ok := seen[key]; ok && info.ModTime().After(prev) {
							g.etFire("file_change", key)
						}
						seen[key] = info.ModTime()
						return nil
					})
					refDir := filepath.Join(root, ".git", "refs", "heads")
					ents, err := os.ReadDir(refDir)
					if err != nil {
						continue
					}
					for _, e := range ents {
						info, err := e.Info()
						if err != nil {
							continue
						}
						key := p.Name() + "/" + e.Name()
						if prev, ok := refs[key]; ok && info.ModTime().After(prev) {
							g.etFire("git_push", p.Name())
						}
						refs[key] = info.ModTime()
					}
				}
			}
		}()
	})
}

// teamPrompt turns the project's team.json into a short Arabic section for the
// builder prompt: the order the roles work in, what each one owns, and any
// problem in the file. No team file means no section, so nothing changes.
func (g *Gateway) teamPrompt(project string) string {
	tf, found, err := g.TeamLoad(project)
	if err != nil || !found || len(tf.Roles) == 0 {
		return ""
	}
	plan := TeamPlan(tf)
	var b strings.Builder
	b.WriteString("فريق المشروع (من team.json):\n")
	for i, name := range plan.RoleOrder {
		duty := ""
		tier := 0
		for _, r := range tf.Roles {
			if r.Name == name {
				duty, tier = r.Duty, r.Tier
			}
		}
		b.WriteString(itoaSD(i+1) + ". " + name)
		if duty != "" {
			b.WriteString(": " + duty)
		}
		if tier > 0 {
			b.WriteString(" (tier " + itoaSD(tier) + ")")
		}
		b.WriteString("\n")
	}
	for _, p := range plan.Problems {
		b.WriteString("ملاحظة على الملف: " + p + "\n")
	}
	return b.String()
}
