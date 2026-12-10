package app

// A18 (group 1 #4, group 5 #1 in the build order): search the FILES of every
// project, not only one. Text files only, results carry the project and the
// file and the matching line. Binary files and the data folder are never
// read: the search is confined to the projects tree.

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type fileSearchHit struct {
	Project string `json:"project"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Text    string `json:"text"`
}

func (g *Gateway) searchAllFiles(q string, limit int) []fileSearchHit {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	ql := strings.ToLower(q)
	var out []fileSearchHit
	root := filepath.Join(g.P.Root, "projects")
	ents, err := os.ReadDir(root)
	if err != nil {
		return out
	}
	for _, d := range ents {
		if !d.IsDir() || !validProjectName(d.Name()) || strings.HasPrefix(d.Name(), "selftest-") {
			continue
		}
		base := filepath.Join(root, d.Name())
		filepath.Walk(base, func(p string, info os.FileInfo, err error) error {
			if err != nil || len(out) >= limit {
				return filepath.SkipAll
			}
			name := info.Name()
			if info.IsDir() {
				if name == ".git" || name == ".zaynox-backups" || name == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			// a link is never followed: a file link into ~/.ssh used to be read and
			// its content came back in the hits (and from there into the model context)
			if info.Mode()&os.ModeSymlink != 0 {
				return nil
			}
			if info.Size() > 1<<20 || strings.Contains(name, "\x00") {
				return nil
			}
			if _, gerr := g.pathReadable(p); gerr != nil {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil || strings.Contains(string(b[:min(len(b), 512)]), "\x00") {
				return nil // binary
			}
			rel := strings.TrimPrefix(p, base+string(filepath.Separator))
			for i, ln := range strings.Split(string(b), "\n") {
				if strings.Contains(strings.ToLower(ln), ql) {
					out = append(out, fileSearchHit{Project: d.Name(), File: rel, Line: i + 1, Text: strings.TrimSpace(ln)})
					if len(out) >= limit {
						return filepath.SkipAll
					}
				}
			}
			return nil
		})
	}
	return out
}

func (g *Gateway) registerFileSearch(mux *http.ServeMux) {
	g.regAPI(mux, "/api/search/files", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		hits := g.searchAllFiles(q, 100)
		if hits == nil {
			hits = []fileSearchHit{}
		}
		jsonOut(w, map[string]any{"ok": true, "q": q, "hits": hits})
	})
}
