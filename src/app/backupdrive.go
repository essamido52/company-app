package app

// A18 (group 2 #18, group 5 #9 in the build order): backup to a flash drive.
// The owner picks the drive path; the archive is written there, never anywhere
// else outside the access roots, and never inside the projects tree.
//
// Two hard rules here, both from real bugs found on the released tree:
//   - the path is compared AFTER resolving symlinks. A link pointing at the
//     projects folder passed the plain-text comparison and the backup landed
//     inside the tree it was backing up.
//   - ".." is a path element, not a substring. A folder named "dir..name" is a
//     perfectly good folder and used to be refused as unsafe.
//   - the zip never carries config/ or data/. config/accounts.enc is the
//     encrypted accounts file and data/app.db is the database; a backup that can
//     be pointed at a project folder must not write those anywhere.

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// pathHasDotDot reports whether any element of the cleaned path is "..".
func pathHasDotDot(p string) bool {
	for _, part := range strings.FieldsFunc(filepath.ToSlash(p), func(r rune) bool { return r == '/' }) {
		if part == ".." {
			return true
		}
	}
	return false
}

// resolveInside reports whether dir is the same as, or inside, root. Both sides
// are resolved through symlinks first so a link cannot hide the real place.
func resolveInside(dir, root string) bool {
	rd, err := filepath.EvalSymlinks(dir)
	if err != nil {
		rd = dir
	}
	rr, err := filepath.EvalSymlinks(root)
	if err != nil {
		rr = root
	}
	if rd2, err := filepath.Abs(rd); err == nil {
		rd = rd2
	}
	if rr2, err := filepath.Abs(rr); err == nil {
		rr = rr2
	}
	return rd == rr || strings.HasPrefix(rd, rr+string(filepath.Separator))
}

func (g *Gateway) registerBackupDrive(mux *http.ServeMux) {
	g.regAPI(mux, "/api/backup/drive", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Path string `json:"path"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		p := strings.TrimSpace(in.Path)
		if p == "" {
			writeErr(w, 400, "اكتب مسار الفلاشة (زي /media/usb أو D:\\)")
			return
		}
		abs, err := filepath.Abs(p)
		if err != nil || pathHasDotDot(abs) {
			writeErr(w, 400, "المسار غير سليم")
			return
		}
		st, err := os.Stat(abs)
		if err != nil || !st.IsDir() {
			writeErr(w, 400, "المسار ده مش موجود أو مش فولدر")
			return
		}
		// the shared writer guard: no backup inside the projects tree, inside the
		// app's own data/config folders, or inside a credentials folder, and a
		// symlink is judged by where it really lands
		real, werr := g.pathWritable(abs)
		if werr != nil {
			writeErr(w, 400, werr.Error())
			return
		}
		dest := filepath.Join(real, "zaynox-backup-"+time.Now().Format("2006-01-02-150405")+".zip")
		n, size, err := sdZipProjectSkippingTop(g.P.Root, dest, "config", "data")
		if err != nil {
			writeErr(w, 500, "النسخة ماتعملتش: "+err.Error())
			return
		}
		g.logDecision("backup", "نسخة احتياطية على الفلاشة: "+dest, "طلب المستخدم من الشاشة")
		jsonOut(w, map[string]any{"ok": "النسخة اتحفظت في: " + dest, "file": dest, "files": n, "bytes": size,
			"note": "النسخة فيها المشاريع بس. الإعدادات وقاعدة البيانات والمفاتيح مش جواها."})
	})
}
