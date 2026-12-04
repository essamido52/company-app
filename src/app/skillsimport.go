package app

// Skills import: pulls SKILL.md files from a public skill repo, records the
// repo and its license for every skill, and leaves them disabled until the
// owner reviews them. Only public repositories are read here; nothing is
// executed, and only markdown text is stored.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type ghTree struct {
	Tree []struct {
		Path string `json:"path"`
		Type string `json:"type"`
		SHA  string `json:"sha"`
		Size int    `json:"size"`
	} `json:"tree"`
	Truncated bool `json:"truncated"`
}

type ghRepoInfo struct {
	FullName      string `json:"full_name"`
	DefaultBranch string `json:"default_branch"`
	License       *struct {
		SPDX string `json:"spdx_id"`
		Name string `json:"name"`
	} `json:"license"`
	Private bool `json:"private"`
}

func (g *Gateway) ghGetJSON(path string, out any) (int, error) {
	req, err := http.NewRequest("GET", githubAPIBase+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := g.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != 200 {
		return resp.StatusCode, fmt.Errorf("GitHub رد %d", resp.StatusCode)
	}
	return 200, json.Unmarshal(b, out)
}

func (g *Gateway) handleSkillsImport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Repo       string `json:"repo"`
		Collection string `json:"collection"`
		Ref        string `json:"ref"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	repo := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(in.Repo), "https://github.com/"), "http://github.com/"), ".git")
	if !ghRepoRe.MatchString(repo) {
		writeErr(w, 400, "اسم الـrepo لازم يكون owner/name")
		return
	}
	coll := strings.TrimSpace(in.Collection)
	if coll == "" {
		coll = strings.Split(repo, "/")[1]
	}
	coll = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, coll)

	var info ghRepoInfo
	if code, err := g.ghGetJSON("/repos/"+repo, &info); err != nil {
		msg := err.Error()
		if code == 404 {
			msg = "الـrepo مش موجود أو خاص (الاستيراد هنا للـrepos العامة بس)"
		}
		writeErr(w, 502, msg)
		return
	}
	if info.Private {
		writeErr(w, 400, "الـrepo خاص: الاستيراد هنا للـrepos العامة بس عشان الرخصة تبان وتتسجل")
		return
	}
	lic := "unknown"
	if info.License != nil && info.License.SPDX != "" {
		lic = info.License.SPDX
	} else {
		// GitHub only detects some licenses; ask for the license file directly
		var lf struct {
			License struct {
				SPDX string `json:"spdx_id"`
				Name string `json:"name"`
			} `json:"license"`
		}
		if code, err := g.ghGetJSON("/repos/"+repo+"/license", &lf); err == nil && code == 200 {
			if lf.License.SPDX != "" && lf.License.SPDX != "NOASSERTION" {
				lic = lf.License.SPDX
			} else if lf.License.Name != "" {
				lic = lf.License.Name
			}
		}
	}
	branch := in.Ref
	if branch == "" {
		branch = info.DefaultBranch
	}
	var tree ghTree
	if _, err := g.ghGetJSON("/repos/"+repo+"/git/trees/"+branch+"?recursive=1", &tree); err != nil {
		writeErr(w, 502, "مقدرتش أقرا شجرة الملفات: "+err.Error())
		return
	}
	var targets []struct{ path, sha string }
	for _, t := range tree.Tree {
		if t.Type != "blob" {
			continue
		}
		base := filepath.Base(t.Path)
		if strings.EqualFold(base, "SKILL.md") || strings.EqualFold(base, "SKILL.markdown") {
			if t.Size > 300*1024 {
				continue
			}
			targets = append(targets, struct{ path, sha string }{t.Path, t.SHA})
			if len(targets) >= 300 {
				break
			}
		}
	}
	if len(targets) == 0 {
		writeErr(w, 404, "مفيش ملفات SKILL.md في الـrepo ده")
		return
	}
	items := g.skillsLoadIndex()
	byKey := map[string]int{}
	for i, s := range items {
		byKey[s.Repo+"|"+s.Path] = i
	}
	added, updated, skipped, totalChars := 0, 0, 0, 0
	for _, t := range targets {
		raw := githubRawBase + "/" + repo + "/" + branch + "/" + t.path
		req, err := http.NewRequest("GET", raw, nil)
		if err != nil {
			skipped++
			continue
		}
		resp, err := g.client.Do(req)
		if err != nil {
			skipped++
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300*1024))
		resp.Body.Close()
		if resp.StatusCode != 200 || len(b) == 0 {
			skipped++
			continue
		}
		body := string(b)
		dir := filepath.Base(filepath.Dir(t.path))
		name, desc := skillsFrontmatter(body, dir)
		fileName := scSkillFileName(name)
		rel := filepath.Join(coll, fileName+".md")
		if err := os.MkdirAll(filepath.Join(g.skillsDir(), coll), 0o755); err != nil {
			skipped++
			continue
		}
		if err := os.WriteFile(filepath.Join(g.skillsDir(), rel), []byte(body), 0o644); err != nil {
			skipped++
			continue
		}
		rec := libSkill{
			Name: name, Collection: coll, Description: desc, License: lic, Repo: repo,
			URL: "https://github.com/" + repo + "/blob/" + branch + "/" + t.path,
			SHA: t.sha, Enabled: false, Reviewed: false, Chars: len(body), Risk: skillRisk(body),
			AddedAt: g.now().Format(time.RFC3339), Path: rel,
		}
		key := repo + "|" + rel
		if i, ok := byKey[key]; ok {
			rec.Enabled = items[i].Enabled
			rec.Reviewed = items[i].Reviewed
			rec.AddedAt = items[i].AddedAt
			items[i] = rec
			updated++
		} else {
			byKey[key] = len(items)
			items = append(items, rec)
			added++
		}
		totalChars += len(body)
	}
	if err := g.skillsSaveIndex(items); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	g.logDecision("skills", "استيراد مكتبة مهارات من "+repo, fmt.Sprintf("%d جديد، %d محدث، رخصة %s", added, updated, lic))
	jsonOut(w, map[string]any{
		"ok": "تم", "repo": repo, "collection": coll, "license": lic,
		"added": added, "updated": updated, "skipped": skipped,
		"chars": totalChars, "tokens_est": totalChars / 4,
		"note": "المهارات المستوردة متوقفة لحد ما تراجعها وتفعّلها. المحتوى معرفة مرجعية بس ومش بيتنفذ.",
	})
}

// scSkillFileName turns a skill name taken from a remote file into one safe file name:
// "/", "\\", ":" and control characters become "-", and leading or trailing dots and
// spaces go, so the name can never be a path part (on Windows "../x" climbs out of the
// skills folder and "x:y" is a stream name).
func scSkillFileName(name string) string {
	n := strings.Trim(strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || r < 32 {
			return '-'
		}
		return r
	}, name), ". ")
	if n == "" {
		return "skill"
	}
	return n
}
