package app

// A18 (group 2 #13): clone a project. The folder is copied without .git and
// without backup folders, gets its own fresh git history, and the plan items
// follow with their status (the files are identical, so an accepted item stays
// accepted). Chat, pins, budget and events start clean in the clone.

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
)

// cloneProjectTree copies src into dst, skipping .git and .zaynox-backups.
// Symlinks are never followed.
func cloneProjectTree(src, dst string) (files int, err error) {
	base := filepath.Clean(src)
	err = filepath.WalkDir(base, func(p string, d os.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		rel, rerr := filepath.Rel(base, p)
		if rerr != nil {
			return rerr
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == ".zaynox-backups" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		full, jerr := safeJoin(dst, filepath.ToSlash(rel))
		if jerr != nil {
			return jerr
		}
		in, oerr := os.Open(p)
		if oerr != nil {
			return oerr
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			in.Close()
			return err
		}
		out, cerr := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
		if cerr != nil {
			in.Close()
			return cerr
		}
		_, cerr = io.Copy(out, in)
		out.Close()
		in.Close()
		if cerr != nil {
			return cerr
		}
		files++
		return nil
	})
	return files, err
}

func (g *Gateway) registerProjectClone(mux *http.ServeMux) {
	g.regAPI(mux, "/api/project/clone", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			From string `json:"from"`
			To   string `json:"to"`
		}
		if !readJSONBody(w, r, &in) || !g.okProject(w, in.From) || !g.okProject(w, in.To) {
			return
		}
		if in.From == in.To {
			writeErr(w, 400, "اكتب اسم مختلف عن الأصل")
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
				writeErr(w, 409, "المشروع شغال دلوقتي. وقّفه الأول عشان النسخة تطلع كاملة.")
				return
			}
		}
		if err := os.MkdirAll(dst, 0o755); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		files, err := cloneProjectTree(src, dst)
		if err != nil {
			writeErr(w, 500, "النسخ وقف في النص: "+err.Error())
			return
		}
		// the plan follows with its status: the files are the same files
		if g.Mem != nil {
			if items, lerr := g.Mem.Ledger(in.From); lerr == nil {
				for _, it := range items {
					g.Mem.DB.Exec(`INSERT INTO plan_items(project,num,phase,step,text,text_hash,status,gates_passed,updated) VALUES(?,?,?,?,?,?,?,?,?)`,
						in.To, it.Num, it.Phase, it.Step, it.Text, sha([]byte(it.Text)), it.Status, it.Gates, now())
				}
			}
		}
		if err := GitInit(dst); err == nil {
			GitCommit(dst, "نسخة من المشروع "+in.From)
		}
		g.logDecision("project", "اتعملت نسخة من "+in.From+" باسم "+in.To, "طلب المستخدم من الشاشة")
		jsonOut(w, map[string]any{"ok": "اتعملت نسخة باسم " + in.To, "from": in.From, "to": in.To, "files": files,
			"note": "الشات والـpins والميزانية بيبدأوا فضية في النسخة. تاريخ git القديم مش بيتنسخ، النسخة ليها بداية جديدة."})
	})
}
