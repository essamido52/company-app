package app

// D20: data folder size and cleanup SUGGESTIONS. Nothing is deleted here.

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type sdSizeRow struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
	Human string `json:"human"`
}

func sdHuman(n int64) string {
	const k = 1024.0
	f := float64(n)
	for _, u := range []string{"B", "KB", "MB", "GB"} {
		if f < k || u == "GB" {
			if u == "B" {
				return fmt.Sprintf("%d B", n)
			}
			return fmt.Sprintf("%.1f %s", f, u)
		}
		f /= k
	}
	return ""
}

func sdDirSize(root string) int64 {
	var n int64
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if i, e := d.Info(); e == nil {
				n += i.Size()
			}
		}
		return nil
	})
	return n
}

func sdDataSizes(dir string) (rows []sdSizeRow, total int64) {
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		var n int64
		if e.IsDir() {
			n = sdDirSize(filepath.Join(dir, e.Name()))
		} else if i, err := e.Info(); err == nil {
			n = i.Size()
		}
		total += n
		rows = append(rows, sdSizeRow{e.Name(), n, sdHuman(n)})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Bytes > rows[j].Bytes })
	return
}

// sdCleanupTips only describes what could be removed by the user.
func sdCleanupTips(dir string, now time.Time) []string {
	var tips []string
	old, oldBytes := 0, int64(0)
	ents, _ := os.ReadDir(filepath.Join(dir, "logs"))
	for _, e := range ents {
		if i, err := e.Info(); err == nil && strings.HasPrefix(e.Name(), "gateway-") && now.Sub(i.ModTime()) > 7*24*time.Hour {
			old++
			oldBytes += i.Size()
		}
	}
	if old > 0 {
		tips = append(tips, fmt.Sprintf("فيه %d ملف لوج أقدم من 7 أيام (%s). التطبيق بينضفهم لوحده، أو تقدر تمسحهم بإيدك.", old, sdHuman(oldBytes)))
	}
	if n := sdDirSize(filepath.Join(dir, "archives")); n > 200<<20 {
		tips = append(tips, "مجلد archives كبير ("+sdHuman(n)+"). انقل الأرشيفات القديمة لمكان تاني لو مش محتاجها هنا.")
	}
	if n := sdDirSize(filepath.Join(dir, "uploads")); n > 200<<20 {
		tips = append(tips, "مجلد uploads كبير ("+sdHuman(n)+"). راجع الملفات المرفوعة القديمة.")
	}
	return tips
}

func (g *Gateway) registerDataSize(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/data-size", func(w http.ResponseWriter, r *http.Request) {
		rows, total := sdDataSizes(g.P.Data())
		jsonOut(w, map[string]any{"ok": true, "total": total, "total_human": sdHuman(total), "entries": rows,
			"suggestions": sdCleanupTips(g.P.Data(), g.now()), "deletes_anything": false})
	})
}
