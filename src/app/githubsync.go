package app

// Stream 3, item 20: GitHub import and export. Uses its own optional "GitHub token for
// project sync" setting (GhSyncTokenEnc), which the owner enters himself. It never reuses
// the diagnostics token: that one was approved for diagnostics upload only. No token is
// stored, returned or logged.
// Import: public repos work without a token; private ones need it. Export: pushes the
// project as one commit through the Git Data API, and refuses a public repo unless the
// request says allow_public explicitly.

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var githubAPIBase = "https://api.github.com"
var githubRawBase = "https://raw.githubusercontent.com"

var ghRepoRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}/[A-Za-z0-9_.-]{1,100}$`)
var ghRefRe = regexp.MustCompile(`^[A-Za-z0-9_./-]{1,100}$`)

type ghErr struct {
	Code int
	Msg  string
}

func (e *ghErr) Error() string { return e.Msg }

func (g *Gateway) ghDo(method, p, tok string, body any) ([]byte, int, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, githubAPIBase+p, rd)
	if err != nil {
		return nil, 0, err
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("مش قادر أوصل GitHub: %s", redact(err.Error()))
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 300<<20))
	return b, resp.StatusCode, nil
}

func ghStatusMsg(code int, what string) string {
	switch code {
	case 401:
		return "GitHub رفض التوكن (401). حدّثه في الإعدادات"
	case 403:
		return "GitHub منع الطلب (403): صلاحية التوكن أو rate limit"
	case 404:
		return what + " مش موجود أو التوكن مالوش صلاحية عليه (404)"
	}
	return fmt.Sprintf("GitHub رد %d في %s", code, what)
}

// importZip unpacks a GitHub zipball into dst, dropping the single top-level folder.
func importZip(data []byte, dst string) (int, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return 0, fmt.Errorf("الأرشيف مش سليم")
	}
	n := 0
	var total int64
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		i := strings.Index(name, "/")
		if i < 0 {
			continue
		}
		rel := path.Clean(name[i+1:])
		if rel == "." || rel == "" || strings.HasPrefix(rel, "../") || rel == ".." || path.IsAbs(rel) {
			continue
		}
		if f.FileInfo().IsDir() || !f.Mode().IsRegular() || secretName(rel) {
			continue
		}
		skip := false
		for _, part := range strings.Split(rel, "/") {
			if pkgSkipDirs[part] {
				skip = true
			}
		}
		if skip {
			continue
		}
		if f.UncompressedSize64 > pkgMaxFileSize || n >= pkgMaxFiles {
			continue
		}
		total += int64(f.UncompressedSize64)
		if total > pkgMaxTotal {
			return n, fmt.Errorf("الـ repo أكبر من الحد المسموح")
		}
		full, err := safeJoin(dst, rel)
		if err != nil {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return n, err
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			rc.Close()
			return n, err
		}
		out, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
		if err != nil {
			rc.Close()
			return n, err
		}
		_, err = io.Copy(out, io.LimitReader(rc, pkgMaxFileSize))
		out.Close()
		rc.Close()
		if err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func dirNonEmpty(d string) bool {
	es, err := os.ReadDir(d)
	return err == nil && len(es) > 0
}

func (g *Gateway) ghImport(repo, ref, project string, overwrite bool) (map[string]any, *ghErr) {
	dst := g.projectPath(project)
	if dirNonEmpty(dst) && !overwrite {
		return nil, &ghErr{409, "المشروع موجود وفيه ملفات. ابعت overwrite:true لو عايز تكتب فوقه"}
	}
	tok := g.ghSyncToken()
	p := "/repos/" + repo + "/zipball"
	if ref != "" {
		p += "/" + url.PathEscape(ref)
	}
	b, code, err := g.ghDo("GET", p, tok, nil)
	if err != nil {
		return nil, &ghErr{502, err.Error()}
	}
	if code != 200 {
		m := ghStatusMsg(code, "الـ repo")
		if tok == "" && (code == 404 || code == 401 || code == 403) {
			m += ". مفيش توكن GitHub متسجل، لو الـ repo خاص ضيفه في الإعدادات"
		}
		return nil, &ghErr{502, m}
	}
	// unpack into a temp dir first so a bad archive never half-overwrites a project
	tmp, err := os.MkdirTemp(g.P.Data(), "ghimport-")
	if err != nil {
		os.MkdirAll(g.P.Data(), 0o755)
		tmp, err = os.MkdirTemp(g.P.Data(), "ghimport-")
		if err != nil {
			return nil, &ghErr{500, err.Error()}
		}
	}
	defer os.RemoveAll(tmp)
	n, err := importZip(b, tmp)
	if err != nil {
		return nil, &ghErr{400, err.Error()}
	}
	if n == 0 {
		return nil, &ghErr{400, "الـ repo فاضي"}
	}
	if overwrite {
		os.RemoveAll(dst)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return nil, &ghErr{500, err.Error()}
	}
	if err := os.Rename(tmp, dst); err != nil {
		return nil, &ghErr{500, err.Error()}
	}
	os.Chmod(dst, 0o755)
	os.MkdirAll(tmp, 0o755) // so the deferred RemoveAll has nothing to complain about
	indexed := 0
	if g.Mem != nil {
		indexed, _ = g.Mem.IndexProject(project, dst)
	}
	g.logDecision("github-import", repo+" -> "+project, fmt.Sprintf("%d files, ref=%q, token=%v", n, ref, tok != ""))
	return map[string]any{"ok": true, "project": project, "repo": repo, "files": n, "indexed": indexed, "used_token": tok != ""}, nil
}

func (g *Gateway) ghExport(repo, branch, msg, project string, allowPublic bool) (map[string]any, *ghErr) {
	tok := g.ghSyncToken()
	if tok == "" {
		return nil, &ghErr{400, "مفيش توكن GitHub متسجل. ضيفه في الإعدادات الأول"}
	}
	dir := g.projectPath(project)
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return nil, &ghErr{404, "المشروع مش موجود"}
	}
	files, skipped, err := collectProjectFiles(dir)
	if err != nil {
		return nil, &ghErr{500, err.Error()}
	}
	if len(files) == 0 {
		return nil, &ghErr{400, "المشروع مفيهوش ملفات للرفع"}
	}
	b, code, err := g.ghDo("GET", "/repos/"+repo, tok, nil)
	if err != nil {
		return nil, &ghErr{502, err.Error()}
	}
	if code != 200 {
		return nil, &ghErr{502, ghStatusMsg(code, "الـ repo")}
	}
	var meta struct {
		Private       bool   `json:"private"`
		DefaultBranch string `json:"default_branch"`
		Permissions   struct {
			Push bool `json:"push"`
		} `json:"permissions"`
	}
	json.Unmarshal(b, &meta)
	if !meta.Private && !allowPublic {
		return nil, &ghErr{400, "الـ repo ده public. الرفع بيتم على repo خاص إلا لو اتأكدت وبعت allow_public:true"}
	}
	if branch == "" {
		branch = meta.DefaultBranch
	}
	if branch == "" || !ghRefRe.MatchString(branch) {
		return nil, &ghErr{400, "اسم الفرع غلط"}
	}
	var parent, baseTree string
	rb, rc, err := g.ghDo("GET", "/repos/"+repo+"/git/ref/heads/"+branch, tok, nil)
	if err != nil {
		return nil, &ghErr{502, err.Error()}
	}
	if rc == 200 {
		var ref struct {
			Object struct {
				SHA string `json:"sha"`
			} `json:"object"`
		}
		json.Unmarshal(rb, &ref)
		parent = ref.Object.SHA
		cb, cc, _ := g.ghDo("GET", "/repos/"+repo+"/git/commits/"+parent, tok, nil)
		if cc != 200 {
			return nil, &ghErr{502, ghStatusMsg(cc, "الـ commit")}
		}
		var cm struct {
			Tree struct {
				SHA string `json:"sha"`
			} `json:"tree"`
		}
		json.Unmarshal(cb, &cm)
		baseTree = cm.Tree.SHA
	} else if rc != 404 && rc != 409 {
		return nil, &ghErr{502, ghStatusMsg(rc, "الفرع")}
	} else if rc == 409 || meta.DefaultBranch == "" {
		return nil, &ghErr{400, "الـ repo فاضي تماما. اعمل فيه commit أول (مثلا README) من GitHub وبعدين جرب تاني"}
	}
	// a missing branch (404) on a non-empty repo: new branch off nothing is refused to
	// avoid orphan history; branch from the default branch instead.
	if rc == 404 {
		db, dc, _ := g.ghDo("GET", "/repos/"+repo+"/git/ref/heads/"+meta.DefaultBranch, tok, nil)
		if dc != 200 {
			return nil, &ghErr{400, "الفرع مش موجود ومش قادر أقرا الفرع الأساسي"}
		}
		var ref struct {
			Object struct {
				SHA string `json:"sha"`
			} `json:"object"`
		}
		json.Unmarshal(db, &ref)
		parent = ref.Object.SHA
		cb, cc, _ := g.ghDo("GET", "/repos/"+repo+"/git/commits/"+parent, tok, nil)
		if cc != 200 {
			return nil, &ghErr{502, ghStatusMsg(cc, "الـ commit")}
		}
		var cm struct {
			Tree struct {
				SHA string `json:"sha"`
			} `json:"tree"`
		}
		json.Unmarshal(cb, &cm)
		baseTree = cm.Tree.SHA
	}
	type entry struct {
		Path string `json:"path"`
		Mode string `json:"mode"`
		Type string `json:"type"`
		SHA  string `json:"sha"`
	}
	var tree []entry
	for _, f := range files {
		data, err := os.ReadFile(f.abs)
		if err != nil {
			return nil, &ghErr{500, err.Error()}
		}
		bb, bc, err := g.ghDo("POST", "/repos/"+repo+"/git/blobs", tok, map[string]string{"content": base64.StdEncoding.EncodeToString(data), "encoding": "base64"})
		if err != nil {
			return nil, &ghErr{502, err.Error()}
		}
		if bc != 201 {
			return nil, &ghErr{502, ghStatusMsg(bc, "رفع الملف "+f.Path)}
		}
		var bl struct {
			SHA string `json:"sha"`
		}
		json.Unmarshal(bb, &bl)
		mode := "100644"
		if st, e := os.Stat(f.abs); e == nil && st.Mode()&0o111 != 0 {
			mode = "100755"
		}
		tree = append(tree, entry{f.Path, mode, "blob", bl.SHA})
	}
	treeReq := map[string]any{"tree": tree}
	if baseTree != "" {
		treeReq["base_tree"] = baseTree
	}
	tb, tc, err := g.ghDo("POST", "/repos/"+repo+"/git/trees", tok, treeReq)
	if err != nil {
		return nil, &ghErr{502, err.Error()}
	}
	if tc != 201 {
		return nil, &ghErr{502, ghStatusMsg(tc, "الـ tree")}
	}
	var tr struct {
		SHA string `json:"sha"`
	}
	json.Unmarshal(tb, &tr)
	if msg == "" {
		msg = "Zaynox export: " + project + " (" + g.now().UTC().Format("2006-01-02 15:04") + " UTC)"
	}
	creq := map[string]any{"message": msg, "tree": tr.SHA, "parents": []string{parent}}
	cb, cc, err := g.ghDo("POST", "/repos/"+repo+"/git/commits", tok, creq)
	if err != nil {
		return nil, &ghErr{502, err.Error()}
	}
	if cc != 201 {
		return nil, &ghErr{502, ghStatusMsg(cc, "الـ commit")}
	}
	var cm struct {
		SHA string `json:"sha"`
	}
	json.Unmarshal(cb, &cm)
	if rc == 200 {
		_, uc, err := g.ghDo("PATCH", "/repos/"+repo+"/git/refs/heads/"+branch, tok, map[string]any{"sha": cm.SHA, "force": false})
		if err != nil {
			return nil, &ghErr{502, err.Error()}
		}
		if uc != 200 {
			return nil, &ghErr{502, ghStatusMsg(uc, "تحديث الفرع (ممكن حد غيّره، جرب تاني)")}
		}
	} else {
		_, uc, err := g.ghDo("POST", "/repos/"+repo+"/git/refs", tok, map[string]any{"ref": "refs/heads/" + branch, "sha": cm.SHA})
		if err != nil {
			return nil, &ghErr{502, err.Error()}
		}
		if uc != 201 {
			return nil, &ghErr{502, ghStatusMsg(uc, "إنشاء الفرع")}
		}
	}
	g.logDecision("github-export", project+" -> "+repo+"@"+branch, fmt.Sprintf("%d files, commit %s, private=%v", len(files), cm.SHA, meta.Private))
	return map[string]any{"ok": true, "repo": repo, "branch": branch, "commit": cm.SHA, "files": len(files), "skipped": skipped, "private": meta.Private, "url": "https://github.com/" + repo + "/commit/" + cm.SHA}, nil
}

func (g *Gateway) registerStream3GitHub(mux *http.ServeMux) {
	g.regAPI(mux, "/api/github/status", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]any{"has_token": g.ghSyncToken() != ""})
	})
	g.regAPI(mux, "/api/github/import", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Repo      string `json:"repo"`
			Ref       string `json:"ref"`
			Project   string `json:"project"`
			Overwrite bool   `json:"overwrite"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		in.Repo = strings.TrimSpace(in.Repo)
		in.Repo = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(in.Repo, "https://github.com/"), "http://github.com/"), ".git")
		if !ghRepoRe.MatchString(in.Repo) {
			writeErr(w, 400, "اسم الـ repo لازم يكون owner/name")
			return
		}
		if in.Ref != "" && !ghRefRe.MatchString(in.Ref) {
			writeErr(w, 400, "اسم الفرع/الـ tag غلط")
			return
		}
		if in.Project == "" {
			in.Project = strings.NewReplacer(".", "-").Replace(strings.SplitN(in.Repo, "/", 2)[1])
		}
		if !projectNameRe.MatchString(in.Project) {
			writeErr(w, 400, "اسم المشروع غير سليم (حروف إنجليزي وأرقام وشرطة بس)")
			return
		}
		res, e := g.ghImport(in.Repo, in.Ref, in.Project, in.Overwrite)
		if e != nil {
			writeErr(w, e.Code, e.Msg)
			return
		}
		jsonOut(w, res)
	})
	g.regAPI(mux, "/api/github/export", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Repo        string `json:"repo"`
			Branch      string `json:"branch"`
			Message     string `json:"message"`
			Project     string `json:"project"`
			AllowPublic bool   `json:"allow_public"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		in.Repo = strings.TrimSpace(in.Repo)
		if !ghRepoRe.MatchString(in.Repo) {
			writeErr(w, 400, "اسم الـ repo لازم يكون owner/name")
			return
		}
		if !projectNameRe.MatchString(in.Project) {
			writeErr(w, 400, "اسم المشروع غير سليم (حروف إنجليزي وأرقام وشرطة بس)")
			return
		}
		res, e := g.ghExport(in.Repo, in.Branch, in.Message, in.Project, in.AllowPublic)
		if e != nil {
			writeErr(w, e.Code, e.Msg)
			return
		}
		jsonOut(w, res)
	})
}

// ghSyncToken decrypts the owner-entered project-sync token (empty when unset).
func (g *Gateway) ghSyncToken() string {
	g.mu.Lock()
	enc := g.settings.GhSyncTokenEnc
	g.mu.Unlock()
	if enc == "" {
		return ""
	}
	k, err := loadMasterKey(g.P)
	if err != nil {
		return ""
	}
	b, err := decrypt(k, []byte(strings.TrimSpace(enc)))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// registerStream3Token lets the owner save or clear the project-sync token.
func (g *Gateway) registerStream3Token(mux *http.ServeMux) {
	g.regAPI(mux, "/api/github/token", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Token string `json:"token"`
			Clear bool   `json:"clear"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		g.mu.Lock()
		if in.Clear {
			g.settings.GhSyncTokenEnc = ""
		} else if t := strings.TrimSpace(in.Token); t != "" {
			k, err := loadMasterKey(g.P)
			if err != nil {
				g.mu.Unlock()
				writeErr(w, 500, "مفتاح التشفير مش متاح")
				return
			}
			enc, err := encrypt(k, []byte(t))
			if err != nil {
				g.mu.Unlock()
				writeErr(w, 500, "التشفير فشل")
				return
			}
			g.settings.GhSyncTokenEnc = string(enc)
		}
		s := g.settings
		_ = writeJSON(g.P.Settings(), s)
		g.mu.Unlock()
		jsonOut(w, map[string]any{"ok": true, "has_token": s.GhSyncTokenEnc != ""})
	})
}
