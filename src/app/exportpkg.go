package app

// Stream 3, item 19: full project export package. One zip holds the whole project:
// its files, the plan ledger, chat, events, checkpoints and a manifest with a sha256
// per file. Secrets are never packed (key-like names are skipped, key-like text in
// chat/events is redacted).

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	pkgMaxFiles    = 5000
	pkgMaxFileSize = 20 << 20
	pkgMaxTotal    = 200 << 20
)

var pkgSkipDirs = map[string]bool{".git": true, "node_modules": true, ".zaynox-backups": true, "__pycache__": true, ".venv": true}

// secretName says a file must never leave the machine inside a package or a push.
func secretName(name string) bool {
	n := strings.ToLower(filepath.Base(name))
	if n == ".env" || strings.HasPrefix(n, ".env.") || n == "master.key" || n == "id_rsa" || n == "id_ed25519" {
		return true
	}
	// the rest of the files that carry a credential, by their real names
	switch n {
	case "id_ecdsa", "id_dsa", "credentials", ".npmrc", ".netrc", ".git-credentials",
		"keystore", ".keystore", ".pgpass", ".htpasswd", "secrets.json", "service-account.json":
		return true
	}
	if strings.HasSuffix(n, ".keystore") || strings.HasSuffix(n, ".jks") || strings.HasSuffix(n, ".kdbx") {
		return true
	}
	for _, ext := range []string{".pem", ".key", ".p12", ".pfx", ".enc"} {
		if strings.HasSuffix(n, ext) {
			return true
		}
	}
	// Cloud and tool credential files: some names are too common to judge alone
	// (config, config.json), so the folder that holds them decides. token.json is
	// also refused on its own name, the way Google's OAuth client names it.
	p := "/" + strings.ToLower(filepath.ToSlash(name))
	for _, suf := range []string{
		"/.kube/config",
		"/.docker/config.json",
		"/.config/gcloud/application_default_credentials.json",
		"/.azure/accessTokens.json",
		"/.oci/config",
	} {
		if strings.HasSuffix(p, suf) {
			return true
		}
	}
	if n == "token.json" {
		return true
	}
	return false
}

type pkgFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	abs    string
}

type pkgSkipped struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// collectProjectFiles walks dir (regular files only, no symlinks) and returns the files
// that may be packed plus the ones skipped with a reason. Sorted by path.
func collectProjectFiles(dir string) ([]pkgFile, []pkgSkipped, error) {
	var files []pkgFile
	var skipped []pkgSkipped
	var total int64
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, werr error) error {
		if d != nil && scLinkType(d.Type()) { // never read through a symlink or junction
			return nil
		}
		if werr != nil {
			return werr
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			if pkgSkipDirs[d.Name()] {
				skipped = append(skipped, pkgSkipped{rel + "/", "مجلد مستبعد"})
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			skipped = append(skipped, pkgSkipped{rel, "مش ملف عادي"})
			return nil
		}
		if secretName(rel) {
			skipped = append(skipped, pkgSkipped{rel, "ملف أسرار، مش بيتصدّر أبدا"})
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() > pkgMaxFileSize {
			skipped = append(skipped, pkgSkipped{rel, "أكبر من 20MB"})
			return nil
		}
		if len(files) >= pkgMaxFiles || total+info.Size() > pkgMaxTotal {
			skipped = append(skipped, pkgSkipped{rel, "تعدّى حد الحزمة"})
			return nil
		}
		h := sha256.New()
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return err
		}
		total += info.Size()
		files = append(files, pkgFile{Path: rel, Size: info.Size(), SHA256: hex.EncodeToString(h.Sum(nil)), abs: p})
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, skipped, err
}

func (g *Gateway) projectPath(p string) string { return filepath.Join(g.P.Root, "projects", p) }

type pkgManifest struct {
	Format    string       `json:"format"`
	Project   string       `json:"project"`
	CreatedAt string       `json:"created_at"`
	Files     []pkgFile    `json:"files"`
	Skipped   []pkgSkipped `json:"skipped"`
	Plan      struct {
		Accepted int `json:"accepted"`
		Total    int `json:"total"`
	} `json:"plan"`
	Counts map[string]int `json:"counts"`
}

func zipAddBytes(zw *zip.Writer, name string, b []byte) error {
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

func (g *Gateway) memRows(q string, args []any, cols int) []map[string]any {
	if g.Mem == nil {
		return nil
	}
	rows, err := g.Mem.DB.Query(q, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	names, _ := rows.Columns()
	var out []map[string]any
	for rows.Next() {
		vals := make([]any, cols)
		ptrs := make([]any, cols)
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if rows.Scan(ptrs...) != nil {
			continue
		}
		m := map[string]any{}
		for i, n := range names {
			v := vals[i]
			if b, ok := v.([]byte); ok {
				v = string(b)
			}
			if s, ok := v.(string); ok {
				v = redact(s)
			}
			m[n] = v
		}
		out = append(out, m)
	}
	return out
}

// buildProjectPackage writes the whole package as a zip into w.
func (g *Gateway) buildProjectPackage(project string, w io.Writer) (*pkgManifest, error) {
	dir := g.projectPath(project)
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return nil, fmt.Errorf("المشروع مش موجود")
	}
	files, skipped, err := collectProjectFiles(dir)
	if err != nil {
		return nil, err
	}
	man := &pkgManifest{Format: "zaynox-project-package/1", Project: project, CreatedAt: g.now().UTC().Format("2006-01-02T15:04:05Z"), Files: files, Skipped: skipped, Counts: map[string]int{}}
	zw := zip.NewWriter(w)
	for _, f := range files {
		b, err := os.ReadFile(f.abs)
		if err != nil {
			return nil, err
		}
		if err := zipAddBytes(zw, "files/"+f.Path, b); err != nil {
			return nil, err
		}
	}
	if g.Mem != nil {
		if items, err := g.Mem.Ledger(project); err == nil {
			b, _ := json.MarshalIndent(items, "", "  ")
			zipAddBytes(zw, "plan.json", b)
			var md bytes.Buffer
			for _, it := range items {
				fmt.Fprintf(&md, "%d. [%s] %s\n", it.Num, it.Status, it.Text)
			}
			zipAddBytes(zw, "plan.md", md.Bytes())
			man.Counts["plan_items"] = len(items)
		}
		if a, t, err := g.Mem.Progress(project); err == nil {
			man.Plan.Accepted, man.Plan.Total = a, t
		}
		sets := []struct{ name, q string }{
			{"chat.json", `SELECT id,ts,who,text FROM chat_msgs WHERE project=? ORDER BY id`},
			{"events.json", `SELECT id,ts,kind,role,model,item,text FROM events WHERE project=? ORDER BY id`},
			{"checkpoints.json", `SELECT id,ts,item,note,state FROM checkpoints WHERE project=? ORDER BY id`},
		}
		for _, s := range sets {
			cols := strings.Count(strings.SplitN(s.q, " FROM", 2)[0], ",") + 1
			rows := g.memRows(s.q, []any{project}, cols)
			if rows == nil {
				rows = []map[string]any{}
			}
			b, _ := json.MarshalIndent(rows, "", "  ")
			zipAddBytes(zw, s.name, b)
			man.Counts[strings.TrimSuffix(s.name, ".json")] = len(rows)
		}
	}
	man.Counts["files"] = len(files)
	mb, _ := json.MarshalIndent(man, "", "  ")
	if err := zipAddBytes(zw, "manifest.json", mb); err != nil {
		return nil, err
	}
	return man, zw.Close()
}

func (g *Gateway) registerStream3(mux *http.ServeMux) {
	g.regAPI(mux, "/api/project/export-package", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			writeErr(w, 405, "GET")
			return
		}
		p := r.URL.Query().Get("project")
		if !projectNameRe.MatchString(p) {
			writeErr(w, 400, "اسم المشروع غير سليم (حروف إنجليزي وأرقام وشرطة بس)")
			return
		}
		var buf bytes.Buffer
		man, err := g.buildProjectPackage(p, &buf)
		if err != nil {
			code := 500
			if err.Error() == "المشروع مش موجود" {
				code = 404
			}
			writeErr(w, code, err.Error())
			return
		}
		g.logDecision("export", "project package "+p, fmt.Sprintf("%d files, %d skipped", len(man.Files), len(man.Skipped)))
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="`+p+`-package.zip"`)
		w.Write(buf.Bytes())
	})
	g.regAPI(mux, "/api/project/export-manifest", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("project")
		if !projectNameRe.MatchString(p) {
			writeErr(w, 400, "اسم المشروع غير سليم")
			return
		}
		if _, err := os.Stat(g.projectPath(p)); err != nil {
			writeErr(w, 404, "المشروع مش موجود")
			return
		}
		files, skipped, err := collectProjectFiles(g.projectPath(p))
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		jsonOut(w, map[string]any{"project": p, "files": files, "skipped": skipped})
	})
	g.registerStream3GitHub(mux)
	g.registerStream3Token(mux)
}
