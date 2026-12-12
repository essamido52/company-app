package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"
)

// 175: خطأ في أي جوروتين كان بيقتل العملية كلها من غير أثر، فالبرنامج كان يختفي
// في نص التشغيل والواجهة تسأل وترجع فاضي. من هنا: كل شغل خلفي بيمسك نفسه،
// والخطأ بيتكتب في data/crash.log والعملية تفضل حية وترد على الـAPI.

// CrashLog writes one panic down and never returns an error: losing the note is
// worse than losing the call, but a failed write must not panic on top of a panic.
func (g *Gateway) CrashLog(where, project string, rec any, stack []byte) {
	line := fmt.Sprintf("%s pid=%d where=%s project=%s panic=%v\n%s\n",
		time.Now().Format(time.RFC3339), os.Getpid(), where, project, rec, string(stack))
	dir := ""
	if g != nil {
		func() { defer func() { _ = recover() }(); dir = g.P.Data() }()
	}
	if dir == "" {
		dir = os.TempDir()
	}
	_ = os.MkdirAll(dir, 0o755)
	f, err := os.OpenFile(filepath.Join(dir, "crash.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err == nil {
		_, _ = f.WriteString(line)
		_ = f.Close()
	}
	if g != nil {
		func() {
			defer func() { _ = recover() }() // the note itself must not take the process down
			g.engine().emit(project, "error", "النظام", "", 0,
				"حصل خطأ داخلي ("+where+") والبرنامج لسه شغال. التفاصيل في data/crash.log")
		}()
	}
}

// safeGo runs a background job so a panic inside it is written down instead of
// killing the whole program. The job's own cleanup still runs, and the process
// keeps serving.
func (g *Gateway) safeGo(name, project string, fn func()) {
	g.bg.Add(1)
	go func() {
		defer g.bg.Done()
		defer func() {
			if rec := recover(); rec != nil {
				g.CrashLog(name, project, rec, debug.Stack())
			}
		}()
		fn()
	}()
}

// recoverHTTP answers a panicking request with a real error instead of a dead
// connection, so the screen can say what happened.
func (g *Gateway) recoverHTTP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				g.CrashLog("http "+r.URL.Path, r.URL.Query().Get("project"), rec, debug.Stack())
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusInternalServerError)
				b, _ := json.Marshal(map[string]string{
					"error": "حصل خطأ داخلي في الباك-إند وهو لسه شغال. التفاصيل في data/crash.log",
				})
				_, _ = w.Write(b)
			}
		}()
		next.ServeHTTP(w, r)
	})
}
