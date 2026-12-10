package app

// A20b: how far the program may read on this machine, chosen by the owner.
//
// Three modes, and only the roots change: every path still goes through the same
// confineAbs rules (no UNC or device tricks, and a link that lands outside the root is
// refused).
//
//	projects  the project folders and the app's upload folder (the default, as A20)
//	machine   every drive of this machine
//	custom    only the folders the owner lists
//
// In every mode the app's own data folder and the files that hold keys or credentials stay
// closed: the model must never be able to read a stored key, whatever the mode says.
// A switch is an explicit act from this machine and is logged with who, when, from what
// and to what. Whole-machine needs a second, explicit confirmation of the warning.

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	accProjects = "projects"
	accMachine  = "machine"
	accCustom   = "custom"
)

const accWarning = "الوضع ده بيخلي البرنامج (والموديلات اللي بتشتغل بيه) تقدر تقرا أي ملف على الجهاز كله، مش فولدرات المشاريع بس. ملفات المفاتيح وبيانات البرنامج نفسه فضلت مقفولة. لو مش متأكد، سيبه على «فولدرات المشاريع بس»."

type accessLog struct {
	At     string `json:"at"`
	Who    string `json:"who"`
	From   string `json:"from"`
	To     string `json:"to"`
	Detail string `json:"detail,omitempty"`
}

type accessState struct {
	Mode  string      `json:"mode"`
	Paths []string    `json:"paths"`
	Log   []accessLog `json:"log"`
}

var accMu sync.Mutex

func (g *Gateway) accessPath() string { return filepath.Join(g.P.Data(), "access.json") }

func (g *Gateway) accessLoad() accessState {
	var st accessState
	readJSON(g.accessPath(), &st)
	if st.Mode != accMachine && st.Mode != accCustom {
		st.Mode = accProjects // a missing or unknown value is the closed mode
	}
	return st
}

// accessRoots is what the current mode allows, exactly.
func (g *Gateway) accessRoots() []string {
	accMu.Lock()
	st := g.accessLoad()
	accMu.Unlock()
	return g.accessRootsFor(st)
}

// accessRootsFor is the same answer for a state the caller already holds (and may be
// holding the lock for).
func (g *Gateway) accessRootsFor(st accessState) []string {
	switch st.Mode {
	case accMachine:
		if runtime.GOOS == "windows" {
			var out []string
			for c := 'A'; c <= 'Z'; c++ {
				v := string(c) + `:\`
				if _, err := os.Stat(v); err == nil {
					out = append(out, v)
				}
			}
			return out
		}
		return []string{string(filepath.Separator)}
	case accCustom:
		return append([]string(nil), st.Paths...)
	}
	return []string{filepath.Join(g.P.Root, "projects"), scUploadsDir(g)}
}

// accessClosed says whether a resolved path is in the places that never open.
func (g *Gateway) accessClosed(real string) bool {
	data := filepath.Clean(g.P.Data())
	if d, err := filepath.EvalSymlinks(data); err == nil {
		data = d
	}
	r, err := filepath.Rel(data, filepath.Clean(real))
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) && !filepath.IsAbs(r)
}

func accLabel(m string) string {
	switch m {
	case accMachine:
		return "الجهاز كله"
	case accCustom:
		return "مخصص"
	}
	return "فولدرات المشاريع بس"
}

func accWho(r *http.Request) string {
	if r.Header.Get("X-Zaynox-UI") != "" {
		return "المستخدم من شاشة البرنامج"
	}
	return "المستخدم عبر الـAPI المحلي"
}

func accLoopback(r *http.Request) bool {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		h = r.RemoteAddr
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func (g *Gateway) accessView(st accessState) map[string]any {
	roots := g.accessRootsFor(st)
	log := st.Log
	if len(log) > 20 {
		log = log[len(log)-20:]
	}
	return map[string]any{
		"mode": st.Mode, "mode_label": accLabel(st.Mode), "roots": roots, "custom_paths": st.Paths, "log": log,
		"modes":         []map[string]string{{"id": accProjects, "label": accLabel(accProjects)}, {"id": accMachine, "label": accLabel(accMachine), "warning": accWarning}, {"id": accCustom, "label": accLabel(accCustom)}},
		"always_closed": "فولدر بيانات البرنامج (فيه المفاتيح)، ومجلدات المفاتيح (.ssh وغيره)، وأي ملف شكله سر: مقفولين في كل الأوضاع",
	}
}

func (g *Gateway) registerAccess(mux *http.ServeMux) {
	g.regAPI(mux, "/api/access", func(w http.ResponseWriter, r *http.Request) {
		accMu.Lock()
		st := g.accessLoad()
		accMu.Unlock()
		jsonOut(w, g.accessView(st))
	})
	g.regAPI(mux, "/api/access/mode", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Mode                string `json:"mode"`
			ConfirmWholeMachine bool   `json:"confirm_whole_machine"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		if !accLoopback(r) {
			writeErr(w, 403, "تغيير وضع الوصول مسموح من الجهاز نفسه بس")
			return
		}
		if in.Mode != accProjects && in.Mode != accMachine && in.Mode != accCustom {
			writeErr(w, 400, "الوضع لازم يكون projects أو machine أو custom")
			return
		}
		accMu.Lock()
		defer accMu.Unlock()
		st := g.accessLoad()
		if in.Mode == accMachine && !in.ConfirmWholeMachine {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(409)
			jsonOut(w, map[string]any{"error": map[string]any{"message": accWarning}, "needs_confirmation": true, "warning": accWarning})
			return
		}
		if in.Mode == st.Mode {
			jsonOut(w, g.accessView(st))
			return
		}
		st.Log = append(st.Log, accessLog{At: time.Now().Format("2006-01-02 15:04:05"), Who: accWho(r), From: st.Mode, To: in.Mode})
		from := st.Mode
		st.Mode = in.Mode
		if err := writeJSON(g.accessPath(), st); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		g.logDecision("access", "وضع الوصول للملفات: "+accLabel(from)+" ← "+accLabel(in.Mode), "")
		jsonOut(w, g.accessView(st))
	})
	g.regAPI(mux, "/api/access/paths", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Action string `json:"action"`
			Path   string `json:"path"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		if !accLoopback(r) {
			writeErr(w, 403, "تعديل المسارات المسموحة من الجهاز نفسه بس")
			return
		}
		p := strings.TrimSpace(in.Path)
		accMu.Lock()
		defer accMu.Unlock()
		st := g.accessLoad()
		switch in.Action {
		case "add":
			if strings.ContainsAny(p, "\x00\r\n") || !filepath.IsAbs(p) {
				writeErr(w, 400, "لازم مسار كامل لفولدر موجود")
				return
			}
			p = filepath.Clean(p)
			if real, err := filepath.EvalSymlinks(p); err == nil {
				p = real
			}
			fi, err := os.Stat(p)
			if err != nil || !fi.IsDir() {
				writeErr(w, 400, "الفولدر ده مش موجود")
				return
			}
			if filepath.Dir(p) == p { // a drive or filesystem root is the whole-machine mode
				writeErr(w, 400, "ده الجهاز كله: اختار وضع «الجهاز كله» بتحذيره بدل ما تضيفه هنا")
				return
			}
			if g.accessClosed(p) {
				writeErr(w, 400, "فولدر بيانات البرنامج مقفول في كل الأوضاع")
				return
			}
			// the card says the keys folders are closed in every mode; adding one as a
			// root would make that sentence false, so it is refused here
			if pathInKeyDir(p) {
				writeErr(w, 400, "مجلد مفاتيح مينفعش يبقى جذر مسموح: مفاتيحك مقفولة في كل الأوضاع")
				return
			}
			for _, e := range st.Paths {
				if e == p {
					jsonOut(w, g.accessView(st))
					return
				}
			}
			st.Paths = append(st.Paths, p)
		case "remove":
			var keep []string
			found := false
			// the same spelling add stored: a path can be written many ways (a symlink, a
			// trailing slash, dot segments, a Windows short name), and only the resolved one is
			// in the list. Compare resolved forms, and the same folder by identity.
			want := accCanon(p)
			var wantFI os.FileInfo
			if fi, err := os.Stat(want); err == nil {
				wantFI = fi
			}
			for _, e := range st.Paths {
				same := e == p || e == want || accCanon(e) == want
				if !same && wantFI != nil {
					if efi, err := os.Stat(e); err == nil && os.SameFile(efi, wantFI) {
						same = true
					}
				}
				if same {
					found = true
					continue
				}
				keep = append(keep, e)
			}
			if !found {
				writeErr(w, 404, "المسار ده مش في القايمة")
				return
			}
			st.Paths = keep
		default:
			writeErr(w, 400, "الإجراء لازم يكون add أو remove")
			return
		}
		st.Log = append(st.Log, accessLog{At: time.Now().Format("2006-01-02 15:04:05"), Who: accWho(r), From: st.Mode, To: st.Mode, Detail: in.Action + " " + p})
		if err := writeJSON(g.accessPath(), st); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		g.logDecision("access", "مسار مخصص "+in.Action+": "+p, "")
		jsonOut(w, g.accessView(st))
	})
}

// accCanon is the one spelling of a folder path that the list stores: cleaned, symlinks
// resolved when the folder exists.
func accCanon(p string) string {
	p = filepath.Clean(p)
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return p
}
