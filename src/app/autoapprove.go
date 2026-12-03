package app

// Stream H2: autoapprove. Tiered auto-approval per action kind (write_file,
// delete, run_command, commit, network). Every kind is a separate switch and
// off by default. A file-count cap applies, and dangerous commands (rm,
// curl|sh, chmod) always need manual approval even when the kind is on.
// Stored in data/autoapprove.json. No network access.

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

var aaKinds = []string{"write_file", "delete", "run_command", "commit", "network"}

const aaDefaultMaxFiles = 5
const aaHardMaxFiles = 100

type AutoApproveCfg struct {
	Enabled  map[string]bool `json:"enabled"`
	MaxFiles int             `json:"max_files"`
}

// AutoApproveDecision: Auto true means no prompt needed; otherwise manual approval.
type AutoApproveDecision struct {
	Auto    bool   `json:"auto"`
	Manual  bool   `json:"manual"`
	Reason  string `json:"reason"`
	Neutral bool   `json:"neutral,omitempty"`
}

var aaMu sync.Mutex

func (g *Gateway) aaPath() string { return filepath.Join(g.P.Data(), "autoapprove.json") }

func (g *Gateway) aaLoad() (AutoApproveCfg, bool, error) {
	aaMu.Lock()
	defer aaMu.Unlock()
	c := AutoApproveCfg{Enabled: map[string]bool{}, MaxFiles: aaDefaultMaxFiles}
	b, err := os.ReadFile(g.aaPath())
	if os.IsNotExist(err) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return AutoApproveCfg{Enabled: map[string]bool{}, MaxFiles: aaDefaultMaxFiles}, true, err
	}
	if c.Enabled == nil {
		c.Enabled = map[string]bool{}
	}
	if c.MaxFiles <= 0 {
		c.MaxFiles = aaDefaultMaxFiles
	}
	return c, true, nil
}

func aaValidKind(k string) bool {
	for _, n := range aaKinds {
		if n == k {
			return true
		}
	}
	return false
}

// AutoApproveValidate lists problems in Egyptian Arabic.
func AutoApproveValidate(c AutoApproveCfg) []string {
	var pr []string
	for k := range c.Enabled {
		if !aaValidKind(k) {
			pr = append(pr, "نوع الفعل \""+k+"\" مش معروف. الأنواع: "+strings.Join(aaKinds, ", "))
		}
	}
	if c.MaxFiles < 0 || c.MaxFiles > aaHardMaxFiles {
		pr = append(pr, "max_files لازم يكون بين 1 و "+strconv.Itoa(aaHardMaxFiles))
	}
	return pr
}

var (
	aaReRm     = regexp.MustCompile(`(^|[\s;&|(])(sudo\s+)?rm(\s|$)`)
	aaReChmod  = regexp.MustCompile(`(^|[\s;&|(])(sudo\s+)?chmod(\s|$)`)
	aaRePipeSh = regexp.MustCompile(`(?i)\b(curl|wget)\b[^\n]*\|\s*(sudo\s+)?(ba|z|k)?sh\b`)
)

// AutoApproveDangerous reports whether a command always needs manual approval.
func AutoApproveDangerous(cmd string) (bool, string) {
	switch {
	case aaRePipeSh.MatchString(cmd):
		return true, "تحميل سكربت وتنفيذه (curl | sh)"
	case aaReRm.MatchString(cmd):
		return true, "حذف بـ rm"
	case aaReChmod.MatchString(cmd):
		return true, "تغيير صلاحيات بـ chmod"
	}
	return false, ""
}

// AutoApproveCheck decides for one action. detail is the command line for
// run_command and a path or url otherwise. files is the number of files
// touched (0 when unknown).
func AutoApproveCheck(c AutoApproveCfg, kind, detail string, files int) AutoApproveDecision {
	if !aaValidKind(kind) {
		return AutoApproveDecision{Manual: true, Reason: "نوع الفعل \"" + kind + "\" مش معروف، فهيطلب موافقة يدوية. الأنواع: " + strings.Join(aaKinds, ", ") + "."}
	}
	// Dangerous commands: manual always, whatever the switches say.
	if kind == "run_command" || kind == "delete" {
		if d, why := AutoApproveDangerous(detail); d {
			return AutoApproveDecision{Manual: true, Reason: "الأمر فيه " + why + "، ودي دايمًا بتحتاج موافقة يدوية حتى لو الموافقة التلقائية شغالة."}
		}
	}
	if !c.Enabled[kind] {
		return AutoApproveDecision{Manual: true, Neutral: true, Reason: "الموافقة التلقائية لـ " + kind + " مش مفعّلة (ده الافتراضي)، فهيطلب موافقتك زي العادة."}
	}
	max := c.MaxFiles
	if max <= 0 {
		max = aaDefaultMaxFiles
	}
	if files > max {
		return AutoApproveDecision{Manual: true, Reason: "التغيير فيه " + strconv.Itoa(files) + " ملفات وده فوق السقف (" + strconv.Itoa(max) + ")، فلازم موافقة يدوية."}
	}
	return AutoApproveDecision{Auto: true, Reason: "اتوافق تلقائيًا: " + kind + " مفعّل وفي حدود السقف."}
}

func (g *Gateway) registerAutoapprove(mux *http.ServeMux) {
	mux.HandleFunc("/api/autoapprove", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			var c AutoApproveCfg
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&c); err != nil {
				jsonOut(w, map[string]any{"ok": false, "hint": "الـ JSON مش مفهوم. الشكل: {\"enabled\":{\"write_file\":true},\"max_files\":5}"})
				return
			}
			if c.MaxFiles == 0 {
				c.MaxFiles = aaDefaultMaxFiles
			}
			if pr := AutoApproveValidate(c); len(pr) > 0 {
				jsonOut(w, map[string]any{"ok": false, "hint": "في حاجات محتاجة تتظبط قبل الحفظ.", "problems": pr})
				return
			}
			b, _ := json.MarshalIndent(c, "", "  ")
			aaMu.Lock()
			err := os.MkdirAll(g.P.Data(), 0o755)
			if err == nil {
				err = os.WriteFile(g.aaPath(), b, 0o644)
			}
			aaMu.Unlock()
			if err != nil {
				jsonOut(w, map[string]any{"ok": false, "hint": "مقدرناش نحفظ الإعداد: " + err.Error()})
				return
			}
			jsonOut(w, map[string]any{"ok": true, "summary": "اتحفظ إعداد الموافقة التلقائية.", "config": c, "always_manual": "rm, curl|sh, chmod"})
			return
		}
		c, found, err := g.aaLoad()
		if err != nil {
			jsonOut(w, map[string]any{"ok": false, "hint": "ملف autoapprove.json مش مقروء (" + err.Error() + "). صلّح الـ JSON أو ابعت POST بنسخة جديدة."})
			return
		}
		out := map[string]any{"ok": true, "found": found, "kinds": aaKinds, "config": c, "always_manual": "rm, curl|sh, chmod"}
		if !found {
			out["hint"] = "كل أنواع الموافقة التلقائية متوقفة (الافتراضي). ابعت POST لو عايز تفعّل نوع."
		}
		jsonOut(w, out)
	})
	mux.HandleFunc("/api/autoapprove/check", func(w http.ResponseWriter, r *http.Request) {
		kind := strings.TrimSpace(r.FormValue("kind"))
		if kind == "" {
			jsonOut(w, map[string]any{"ok": false, "hint": "ابعت kind (" + strings.Join(aaKinds, ", ") + ") و detail (الأمر أو المسار)، و files اختياري."})
			return
		}
		files, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("files")))
		c, _, err := g.aaLoad()
		if err != nil {
			jsonOut(w, map[string]any{"ok": true, "auto": false, "manual": true, "neutral": true, "reason": "إعداد الموافقة التلقائية مش مقروء، فهيطلب موافقة يدوية."})
			return
		}
		d := AutoApproveCheck(c, kind, r.FormValue("detail"), files)
		jsonOut(w, map[string]any{"ok": true, "auto": d.Auto, "manual": d.Manual, "reason": d.Reason, "neutral": d.Neutral})
	})
}
