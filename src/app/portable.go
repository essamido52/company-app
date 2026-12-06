package app

// 75: moving the program with all its files to another device, in organised folders, without
// starting from the beginning.
//
// The bundle carries the work: every project's files, the plan, the chats, the lessons and the
// rules, plus a manifest that says exactly what is inside and what the owner must do again.
// Provider keys are NEVER in it: an account travels as its name and provider only, and the
// manifest counts the keys the owner has to paste again. A bundle that carried credentials in a
// zip is how a key ends up on a shared drive.

import (
	"archive/zip"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type portableEntry struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
	Sha   string `json:"sha"`
}

type portableManifest struct {
	App          string          `json:"app"`
	Flavor       string          `json:"flavor"`
	Exported     string          `json:"exported"`
	Files        []portableEntry `json:"files"`
	Tables       map[string]int  `json:"tables"`
	Projects     []string        `json:"projects"`
	Accounts     int             `json:"accounts"`
	KeysIncluded bool            `json:"keys_included"`
	Needs        []string        `json:"needs"`
}

// portableTables is the work state that lives in the database and must travel with the files.
var portableTables = []string{"plan_items", "chat_msgs", "lessons", "lessons_closure", "checkpoints"}

// dumpTable reads a whole table as rows of column->value, without knowing its shape.
func dumpTable(db *sql.DB, table string) ([]map[string]any, []string, error) {
	rows, err := db.Query(`SELECT * FROM ` + table)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, nil, err
	}
	var out []map[string]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, cols, err
		}
		m := map[string]any{}
		for i, c := range cols {
			switch v := vals[i].(type) {
			case []byte:
				m[c] = string(v)
			default:
				m[c] = v
			}
		}
		out = append(out, m)
	}
	return out, cols, rows.Err()
}

// portableProjects lists the projects that really exist on disk.
func (g *Gateway) portableProjects() []string {
	var out []string
	ents, err := os.ReadDir(filepath.Join(g.P.Root, "projects"))
	if err != nil {
		return out
	}
	for _, e := range ents {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// portableExport writes one zip and returns its manifest and path.
func (g *Gateway) portableExport() (*portableManifest, string, error) {
	dir := filepath.Join(g.P.Root, "exports")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, "", err
	}
	path := filepath.Join(dir, "zaynox-portable-"+time.Now().Format("20060102-150405")+".zip")
	f, err := os.Create(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	m := &portableManifest{
		App: "zaynox", Flavor: Flavor, Exported: time.Now().Format(time.RFC3339),
		Tables: map[string]int{}, Projects: g.portableProjects(), KeysIncluded: false,
	}

	addFile := func(rel string, b []byte) error {
		w, err := zw.Create("files/" + rel)
		if err != nil {
			return err
		}
		if _, err := w.Write(b); err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		m.Files = append(m.Files, portableEntry{rel, int64(len(b)), hex.EncodeToString(sum[:])})
		return nil
	}

	// 1) the work itself: project folders, rules, uploads. Never the config folder, because
	// that is where the provider keys live.
	for _, top := range []string{"projects", "rules", "uploads"} {
		root := filepath.Join(g.P.Root, top)
		filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if secretName(d.Name()) || strings.HasSuffix(d.Name(), ".db") || strings.HasSuffix(d.Name(), ".db-wal") {
				return nil
			}
			fi, e := d.Info()
			if e != nil || fi.Size() > 40<<20 {
				return nil
			}
			b, e := os.ReadFile(p)
			if e != nil {
				return nil
			}
			rel, _ := filepath.Rel(g.P.Root, p)
			return addFile(filepath.ToSlash(rel), b)
		})
	}

	// 2) the work state in the database
	for _, t := range portableTables {
		rows, _, err := dumpTable(g.Mem.DB, t)
		if err != nil {
			continue
		}
		m.Tables[t] = len(rows)
		b, _ := json.Marshal(rows)
		w, err := zw.Create("db/" + t + ".json")
		if err != nil {
			return nil, "", err
		}
		if _, err := w.Write(b); err != nil {
			return nil, "", err
		}
	}

	// 3) the accounts without their keys: the owner knows which providers he uses, and the
	// keys stay on the machine that made them.
	type acctOut struct {
		ID, Provider, Label string
		Enabled             bool
	}
	var accts []acctOut
	for _, a := range g.Accounts {
		accts = append(accts, acctOut{a.ID, a.Provider, a.Label, a.Enabled})
	}
	m.Accounts = len(accts)
	b, _ := json.Marshal(accts)
	w, err := zw.Create("db/accounts.json")
	if err != nil {
		return nil, "", err
	}
	if _, err := w.Write(b); err != nil {
		return nil, "", err
	}
	if len(accts) > 0 {
		m.Needs = append(m.Needs, fmt.Sprintf("%d حساب مزود محتاج مفتاحه تاني على الجهاز الجديد (المفاتيح مش بتتنقل)", len(accts)))
	}
	if len(m.Projects) == 0 {
		m.Needs = append(m.Needs, "مفيش مشاريع في النسخة دي")
	}
	mb, _ := json.MarshalIndent(m, "", " ")
	if w, err := zw.Create("manifest.json"); err == nil {
		w.Write(mb)
	}
	if err := zw.Close(); err != nil {
		return nil, "", err
	}
	return m, path, nil
}

// portableImport restores a bundle. apply=false counts only, so the owner sees what will change
// before anything is written.
func (g *Gateway) portableImport(zipPath string, apply bool) (map[string]any, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var m portableManifest
	found := false
	for _, f := range zr.File {
		if f.Name == "manifest.json" {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			b, _ := io.ReadAll(rc)
			rc.Close()
			if err := json.Unmarshal(b, &m); err != nil {
				return nil, fmt.Errorf("المانيفست بايظ: %w", err)
			}
			found = true
		}
	}
	if !found {
		return nil, fmt.Errorf("مفيش manifest.json: الملف ده مش نسخة من البرنامج")
	}
	out := map[string]any{
		"ok": true, "applied": apply, "projects_in_bundle": m.Projects,
		"files_in_bundle": len(m.Files), "tables": m.Tables,
		"keys_included": m.KeysIncluded, "needs": m.Needs,
	}
	var wroteFiles, skippedFiles, addedRows int
	for _, f := range zr.File {
		switch {
		case strings.HasPrefix(f.Name, "files/"):
			rel := strings.TrimPrefix(f.Name, "files/")
			dst := filepath.Join(g.P.Root, filepath.FromSlash(rel))
			if _, err := os.Stat(dst); err == nil {
				skippedFiles++ // an existing file is never overwritten by an import
				continue
			}
			wroteFiles++
			if !apply {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return nil, err
			}
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			b, _ := io.ReadAll(rc)
			rc.Close()
			if err := os.WriteFile(dst, b, 0o644); err != nil {
				return nil, err
			}
		case strings.HasPrefix(f.Name, "db/") && strings.HasSuffix(f.Name, ".json"):
			table := strings.TrimSuffix(strings.TrimPrefix(f.Name, "db/"), ".json")
			if table == "accounts" || !apply {
				continue // accounts are rebuilt by hand with their keys
			}
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			b, _ := io.ReadAll(rc)
			rc.Close()
			var rows []map[string]any
			if json.Unmarshal(b, &rows) != nil {
				continue
			}
			for _, row := range rows {
				if g.insertRowIgnore(table, row) == nil {
					addedRows++
				}
			}
		}
	}
	out["files_written"], out["files_skipped"], out["rows_added"] = wroteFiles, skippedFiles, addedRows
	if !apply {
		out["note"] = "دي معاينة بس: مفيش أي ملف اتكتب ولا أي سطر اتضاف"
	}
	return out, nil
}

// insertRowIgnore adds one row if the same content is not already there. The id belongs to the
// machine that made it, so rows are matched by what they say: otherwise a second import would
// add the same chat message again under a new id.
func (g *Gateway) insertRowIgnore(table string, row map[string]any) error {
	clean := map[string]any{}
	for k, v := range row {
		if k == "id" {
			continue
		}
		clean[k] = v
	}
	if len(clean) == 0 {
		return fmt.Errorf("سطر من غير بيانات")
	}
	cols := make([]string, 0, len(clean))
	for c := range clean {
		cols = append(cols, c)
	}
	sort.Strings(cols)
	ph := make([]string, len(cols))
	cond := make([]string, len(cols))
	vals := make([]any, len(cols))
	for i, c := range cols {
		ph[i] = "?"
		vals[i] = clean[c]
		if clean[c] == nil {
			cond[i] = c + " IS NULL"
		} else {
			cond[i] = c + "=?"
		}
	}
	var n int
	if err := g.Mem.DB.QueryRow("SELECT count(*) FROM "+table+" WHERE "+strings.Join(cond, " AND "), vals...).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("السطر موجود")
	}
	_, err := g.Mem.DB.Exec("INSERT INTO "+table+"("+strings.Join(cols, ",")+") VALUES("+strings.Join(ph, ",")+")", vals...)
	return err
}

func (g *Gateway) registerPortable(mux *http.ServeMux) {
	g.regAPI(mux, "/api/portable/export", func(w http.ResponseWriter, r *http.Request) {
		m, path, err := g.portableExport()
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		b, _ := os.ReadFile(path)
		sum := sha256.Sum256(b)
		jsonOut(w, map[string]any{
			"ok": true, "path": path, "bytes": len(b), "sha256": hex.EncodeToString(sum[:]),
			"files": len(m.Files), "projects": m.Projects, "tables": m.Tables,
			"keys_included": m.KeysIncluded, "needs": m.Needs,
			"note": "المفاتيح مش جوه النسخة: الحسابات بتتنقل بأسمائها وبتحتاج مفتاحها تاني على الجهاز الجديد",
		})
	})
	g.regAPI(mux, "/api/portable/import", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Path  string
			Apply bool
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		if strings.TrimSpace(in.Path) == "" {
			writeErr(w, 400, "قول مسار النسخة")
			return
		}
		out, err := g.portableImport(in.Path, in.Apply)
		if err != nil {
			writeErr(w, 422, err.Error())
			return
		}
		jsonOut(w, out)
	})
}
