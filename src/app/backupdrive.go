package app

// A18 (group 2 #18, group 5 #9 in the build order): backup to a flash drive.
// The owner picks the drive path; the archive is written there, never anywhere
// else outside the access roots. The zip is the same one the archives screen
// makes: projects plus the data folder, no keys... keys ARE in the data folder,
// so the backup stays on the owner's own drive, which is the point of a backup.

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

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
		if err != nil || strings.Contains(abs, "..") {
			writeErr(w, 400, "المسار غير سليم")
			return
		}
		st, err := os.Stat(abs)
		if err != nil || !st.IsDir() {
			writeErr(w, 400, "المسار ده مش موجود أو مش فولدر")
			return
		}
		// the backup stays out of the projects tree: it must not back itself up
		proot := filepath.Join(g.P.Root, "projects")
		if abs == proot || strings.HasPrefix(abs, proot+string(filepath.Separator)) {
			writeErr(w, 400, "اختار فولدر بره شجر المشاريع")
			return
		}
		dest := filepath.Join(abs, "zaynox-backup-"+time.Now().Format("2006-01-02-150405")+".zip")
		n, size, err := sdZipProject(g.P.Root, dest)
		if err != nil {
			writeErr(w, 500, "النسخة ماتعملتش: "+err.Error())
			return
		}
		g.logDecision("backup", "نسخة احتياطية على الفلاشة: "+dest, "طلب المستخدم من الشاشة")
		jsonOut(w, map[string]any{"ok": "النسخة اتحفظت على الفلاشة: " + dest, "file": dest, "files": n, "bytes": size})
	})
}
