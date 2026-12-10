package app

// A18 (group 1 #20): import a folder from the machine as a project.
// The folder must live under one of the current access roots (the mode the
// owner chose in settings); the app's own data folder stays closed in every
// mode. Secret-looking files, caches and symlinks are skipped, never imported.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// importFolderResolve confines the given path to the current access roots, the
// same rule the document reader uses. The answer is a real, existing folder.
func (g *Gateway) importFolderResolve(given string) (string, error) {
	if strings.TrimSpace(given) == "" {
		return "", errors.New("اكتب مسار الفولدر")
	}
	for _, root := range g.accessRoots() {
		got, err := confineAbs(root, given)
		if err != nil {
			continue
		}
		real := got
		if r, e := filepath.EvalSymlinks(got); e == nil {
			real = r
		}
		if g.accessClosed(real) {
			return "", errors.New("فولدر بيانات البرنامج مقفول في كل الأوضاع")
		}
		if pathInKeyDir(real) {
			return "", errors.New("المسار ده جوه مجلد مفاتيح، مش هقراه")
		}
		st, err := os.Stat(real)
		if err != nil || !st.IsDir() {
			return "", errors.New("المسار ده مش فولدر موجود")
		}
		return real, nil
	}
	return "", errors.New("الفولدر ده بره المسموح في وضع الوصول الحالي. غيّر الوضع من الإعدادات أو انقل الفولدر")
}

// importProjectFolder copies src into dst, skipping what must never be
// imported. Symlinks are never followed.
func (g *Gateway) importProjectFolder(src, dst string) (files, skipped int, bytesOut int64, err error) {
	base := filepath.Clean(src)
	err = filepath.WalkDir(base, func(p string, d os.DirEntry, werr error) error {
		if werr != nil {
			skipped++
			return nil
		}
		rel, rerr := filepath.Rel(base, p)
		if rerr != nil {
			return rerr
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "." && pkgSkipDirs[d.Name()] {
				skipped++
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() { // symlinks, devices: never follow
			skipped++
			return nil
		}
		if secretName(rel) {
			skipped++
			return nil
		}
		nested := false
		for _, part := range strings.Split(rel, "/") {
			if pkgSkipDirs[part] {
				nested = true
			}
		}
		if nested {
			skipped++
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			skipped++
			return nil
		}
		if info.Size() > pkgMaxFileSize || files >= pkgMaxFiles || bytesOut+info.Size() > pkgMaxTotal {
			skipped++
			return nil
		}
		full, jerr := safeJoin(dst, rel)
		if jerr != nil {
			skipped++
			return nil
		}
		in, oerr := os.Open(p)
		if oerr != nil {
			skipped++
			return nil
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
		n, cerr := io.Copy(out, io.LimitReader(in, pkgMaxFileSize))
		out.Close()
		in.Close()
		if cerr != nil {
			return cerr
		}
		files++
		bytesOut += n
		return nil
	})
	return files, skipped, bytesOut, err
}

// pathInside says whether p is base itself or lives under it.
func pathInside(base, p string) bool {
	r, err := filepath.Rel(filepath.Clean(base), filepath.Clean(p))
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) && !filepath.IsAbs(r)
}

func (g *Gateway) registerFolderImport(mux *http.ServeMux) {
	g.regAPI(mux, "/api/projects/import-folder", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			writeErr(w, 405, "POST only")
			return
		}
		var in struct {
			Project   string `json:"project"`
			Path      string `json:"path"`
			Overwrite bool   `json:"overwrite"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in) != nil {
			writeErr(w, 400, "الطلب مش JSON سليم")
			return
		}
		if !g.okProject(w, in.Project) {
			return
		}
		src, err := g.importFolderResolve(in.Path)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		dst := g.projectPath(in.Project)
		if pathInside(dst, src) {
			writeErr(w, 400, "مينفعش تستورد المشروع جوه نفسه")
			return
		}
		if pathInside(src, dst) {
			writeErr(w, 400, "الفولدر ده فيه فولدر المشروع نفسه، اختار فولدر أضيق")
			return
		}
		if dirNonEmpty(dst) && !in.Overwrite {
			writeErr(w, 409, "المشروع "+in.Project+" فيه ملفات بالفعل. اختار اسم تاني، أو اسمح بالكتابة فوق اللي موجود.")
			return
		}
		files, skipped, n, err := g.importProjectFolder(src, dst)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		if files == 0 {
			writeErr(w, 400, "الفولدر مفيهوش أي ملف ينفع يتستورد (يمكن كله ملفات سرية أو مجلدات مستبعدة)")
			return
		}
		if err := GitInit(dst); err == nil {
			// a first commit makes the import a known starting point for diffs
			GitCommit(dst, "استيراد المشروع من فولدر على الجهاز")
		}
		jsonOut(w, map[string]any{
			"ok":      "استوردنا " + fmt.Sprint(files) + " ملف للمشروع " + in.Project,
			"project": in.Project,
			"files":   files,
			"skipped": skipped,
			"bytes":   n,
			"note":    "الملفات اللي شكلها سر (زي .env والمفاتيح) واللينكات ومجلدات .git و node_modules مابتتستوردش.",
		})
	})
}
