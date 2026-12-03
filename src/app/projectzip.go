package app

// Import a project from a zip the owner picked from their own machine. This is the
// local counterpart of the GitHub import: same safety rules (no path escapes, no
// secret files, hard size caps), but it does not strip a top folder blindly,
// because a zip made by right-clicking a folder and a zip made by "compress the
// contents" look different.

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const zipImportMax = 200 << 20 // decoded bytes we accept from one upload

// projectZipTopDir returns the single folder every entry lives under, or "" when
// the zip has no such common folder (then every path is kept as it is).
func projectZipTopDir(names []string) string {
	top := ""
	for _, n := range names {
		n = strings.ReplaceAll(n, "\\", "/")
		n = strings.TrimPrefix(n, "./")
		if n == "" {
			continue
		}
		i := strings.Index(n, "/")
		if i < 0 { // a file at the root: no common folder
			return ""
		}
		first := n[:i]
		if top == "" {
			top = first
		} else if top != first {
			return ""
		}
	}
	return top
}

// importProjectZip writes the zip's files under dst and reports what it did.
// Secret-looking files (.env, keys, .pem, .enc) are skipped, never written: an
// imported project must not bring credentials into the program's own tree.
func importProjectZip(data []byte, dst string) (files, skipped int, bytesOut int64, err error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return 0, 0, 0, errors.New("الملف مش zip سليم")
	}
	names := make([]string, 0, len(zr.File))
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	top := projectZipTopDir(names)
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		name = strings.TrimPrefix(name, "./")
		if top != "" {
			name = strings.TrimPrefix(name, top+"/")
		}
		rel := path.Clean(name)
		if rel == "." || rel == "" || rel == ".." || strings.HasPrefix(rel, "../") || path.IsAbs(rel) {
			skipped++
			continue
		}
		if f.FileInfo().IsDir() || !f.Mode().IsRegular() {
			continue
		}
		if secretName(rel) {
			skipped++
			continue
		}
		skipDir := false
		for _, part := range strings.Split(rel, "/") {
			if pkgSkipDirs[part] { // .git, node_modules, caches: never imported
				skipDir = true
			}
		}
		if skipDir {
			skipped++
			continue
		}
		if f.UncompressedSize64 > pkgMaxFileSize || files >= pkgMaxFiles || bytesOut+int64(f.UncompressedSize64) > pkgMaxTotal {
			skipped++
			continue
		}
		full, jerr := safeJoin(dst, rel)
		if jerr != nil {
			skipped++
			continue
		}
		rc, oerr := f.Open()
		if oerr != nil {
			return files, skipped, bytesOut, oerr
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			rc.Close()
			return files, skipped, bytesOut, err
		}
		out, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
		if err != nil {
			rc.Close()
			return files, skipped, bytesOut, err
		}
		n, cerr := io.Copy(out, io.LimitReader(rc, pkgMaxFileSize))
		out.Close()
		rc.Close()
		if cerr != nil {
			return files, skipped, bytesOut, cerr
		}
		files++
		bytesOut += n
	}
	return files, skipped, bytesOut, nil
}

// registerProjectZip wires POST /api/projects/import-zip.
func (g *Gateway) registerProjectZip(mux *http.ServeMux) {
	g.regAPI(mux, "/api/projects/import-zip", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			writeErr(w, 405, "POST only")
			return
		}
		var in struct {
			Project       string `json:"project"`
			ContentBase64 string `json:"content_base64"`
			Overwrite     bool   `json:"overwrite"`
		}
		// 200MB of zip is about 267MB once base64 encoded, so the small default body
		// limit would reject a legal upload at roughly 750KB compressed
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, zipImportMax*4/3+(1<<20))).Decode(&in) != nil {
			writeErr(w, 400, "الطلب مش JSON سليم أو أكبر من الحد (200 ميجا للـzip)")
			return
		}
		if !g.okProject(w, in.Project) {
			return
		}
		if strings.TrimSpace(in.ContentBase64) == "" {
			writeErr(w, 400, "محتاج ملف الـ zip (content_base64)")
			return
		}
		data, err := base64.StdEncoding.DecodeString(in.ContentBase64)
		if err != nil {
			writeErr(w, 400, "المحتوى مش base64 سليم")
			return
		}
		if len(data) > zipImportMax {
			writeErr(w, 400, "الملف أكبر من الحد المسموح (200 ميجا)")
			return
		}
		dst := g.projectPath(in.Project)
		if dirNonEmpty(dst) && !in.Overwrite {
			writeErr(w, 409, "المشروع "+in.Project+" فيه ملفات بالفعل. اختار اسم تاني، أو اسمح بالكتابة فوق اللي موجود.")
			return
		}
		files, skipped, n, err := importProjectZip(data, dst)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		if files == 0 {
			writeErr(w, 400, "الـ zip مفيهوش أي ملف ينفع يتستورد (يمكن كله ملفات سرية أو مجلدات مستبعدة)")
			return
		}
		if err := GitInit(dst); err == nil {
			// a first commit makes the import a known starting point for diffs
			GitCommit(dst, "استيراد المشروع من zip")
		}
		jsonOut(w, map[string]any{
			"ok":      "استوردنا " + fmt.Sprint(files) + " ملف للمشروع " + in.Project,
			"project": in.Project,
			"files":   files,
			"skipped": skipped,
			"bytes":   n,
			"note":    "الملفات اللي شكلها سر (زي .env والمفاتيح) ومجلدات .git و node_modules مابتتستوردش.",
		})
	})
}
