package app

// D28: project archiving: zip a project into data/archives. Nothing is deleted
// and the project is left untouched.

import (
	"archive/zip"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func sdZipProject(root, dest string) (int, int64, error) {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return 0, 0, err
	}
	f, err := os.Create(dest)
	if err != nil {
		return 0, 0, err
	}
	zw := zip.NewWriter(f)
	n := 0
	var werr error
	sdWalk(root, func(p, rel string, size int64) {
		if werr != nil {
			return
		}
		w, err := zw.Create(rel)
		if err != nil {
			werr = err
			return
		}
		src, err := os.Open(p)
		if err != nil {
			return
		}
		defer src.Close()
		if _, err := io.Copy(w, src); err != nil {
			werr = err
			return
		}
		n++
	})
	if cerr := zw.Close(); werr == nil {
		werr = cerr
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		os.Remove(dest)
		return 0, 0, werr
	}
	st, _ := os.Stat(dest)
	return n, st.Size(), nil
}

func (g *Gateway) registerArchive(mux *http.ServeMux) {
	dir := func() string { return filepath.Join(g.P.Data(), "archives") }
	g.regAPI(mux, "/api/d/archives", func(w http.ResponseWriter, r *http.Request) {
		ents, _ := os.ReadDir(dir())
		var names []string
		for _, e := range ents {
			if strings.HasSuffix(e.Name(), ".zip") {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		if len(names) == 0 {
			sdHint(w, "مفيش أرشيفات لسه.", map[string]any{"archives": []string{}})
			return
		}
		jsonOut(w, map[string]any{"ok": true, "archives": names, "folder": dir()})
	})
	g.regAPI(mux, "/api/d/archives/create", func(w http.ResponseWriter, r *http.Request) {
		if !sdPost(w, r) {
			return
		}
		var in struct{ Project string }
		if sdDecode(r, &in) != nil {
			writeErr(w, 400, "الطلب مش JSON سليم")
			return
		}
		src, ok := g.sdProjectDir(w, in.Project)
		if !ok {
			return
		}
		name := in.Project + "-" + g.now().Format("20060102-150405") + ".zip"
		n, size, err := sdZipProject(src, filepath.Join(dir(), name))
		if err != nil {
			writeErr(w, 500, "الأرشفة فشلت: "+redact(err.Error()))
			return
		}
		jsonOut(w, map[string]any{"ok": true, "archive": name, "files": n, "bytes": size, "deleted_anything": false})
	})
}

// sdZipProjectSkippingTop is the same archive as sdZipProject, minus the named
// top-level folders. The drive backup uses it with config and data so the zip
// never carries the encrypted accounts file or the database out of the app.
func sdZipProjectSkippingTop(root, dest string, skipTop ...string) (int, int64, error) {
	skip := map[string]bool{}
	for _, s := range skipTop {
		skip[s] = true
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return 0, 0, err
	}
	f, err := os.Create(dest)
	if err != nil {
		return 0, 0, err
	}
	zw := zip.NewWriter(f)
	n := 0
	var werr error
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || werr != nil {
			return nil
		}
		if p == root {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		top := strings.Split(filepath.ToSlash(rel), "/")[0]
		if skip[top] {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if sdSkipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 || !d.Type().IsRegular() {
			return nil
		}
		w, err := zw.Create(filepath.ToSlash(rel))
		if err != nil {
			werr = err
			return nil
		}
		src, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer src.Close()
		if _, err := io.Copy(w, src); err != nil {
			werr = err
			return nil
		}
		n++
		return nil
	})
	if cerr := zw.Close(); werr == nil {
		werr = cerr
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		os.Remove(dest)
		return 0, 0, werr
	}
	st, _ := os.Stat(dest)
	return n, st.Size(), nil
}
