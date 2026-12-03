package app

// Stream H2: roleperm. Per-role permissions (reviewer, editor, builder, tester):
// read-only flag, allowed file globs, allowed commands and a max file count per
// change. Stored in data/roles.json. With no config the answer is a neutral
// allow with a hint, never a red error. Nothing here touches the network.

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// RoleRule is one role's rules. An empty AllowedGlobs / AllowedCommands list
// means "no restriction on that dimension". MaxFiles 0 means no cap.
type RoleRule struct {
	ReadOnly        bool     `json:"read_only"`
	AllowedGlobs    []string `json:"allowed_globs,omitempty"`
	AllowedCommands []string `json:"allowed_commands,omitempty"`
	MaxFiles        int      `json:"max_files,omitempty"`
}

type RoleFile struct {
	Roles map[string]RoleRule `json:"roles"`
}

// RoleDecision is the result of RoleCheck. Reason is in Egyptian Arabic.
type RoleDecision struct {
	Allow   bool   `json:"allow"`
	Reason  string `json:"reason"`
	Neutral bool   `json:"neutral,omitempty"`
}

var rpRoleNames = []string{"reviewer", "editor", "builder", "tester"}
var rpActions = map[string]bool{"read": true, "write": true, "delete": true, "run": true, "commit": true}
var rpMu sync.Mutex

func (g *Gateway) rpPath() string { return filepath.Join(g.P.Data(), "roles.json") }

func (g *Gateway) rpLoad() (RoleFile, bool, error) {
	rpMu.Lock()
	defer rpMu.Unlock()
	var f RoleFile
	b, err := os.ReadFile(g.rpPath())
	if os.IsNotExist(err) {
		return f, false, nil
	}
	if err != nil {
		return f, false, err
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return f, true, err
	}
	return f, true, nil
}

func rpValidRole(r string) bool {
	for _, n := range rpRoleNames {
		if n == r {
			return true
		}
	}
	return false
}

// RoleValidate lists problems in Egyptian Arabic.
func RoleValidate(f RoleFile) []string {
	var pr []string
	names := make([]string, 0, len(f.Roles))
	for n := range f.Roles {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		r := f.Roles[n]
		if !rpValidRole(n) {
			pr = append(pr, "الدور \""+n+"\" مش معروف. الأدوار: "+strings.Join(rpRoleNames, ", "))
		}
		if r.MaxFiles < 0 {
			pr = append(pr, "max_files للدور "+n+" لازم يكون صفر أو أكتر (صفر يعني من غير سقف)")
		}
		for _, gl := range r.AllowedGlobs {
			if strings.TrimSpace(gl) == "" || strings.Contains(gl, "..") {
				pr = append(pr, "النمط \""+gl+"\" في الدور "+n+" مش سليم (فاضي أو فيه ..)")
			}
		}
		for _, c := range r.AllowedCommands {
			if strings.TrimSpace(c) == "" || strings.ContainsAny(c, " \t;|&<>`$") {
				pr = append(pr, "الأمر \""+c+"\" في الدور "+n+" لازم يكون اسم أمر واحد بس (من غير مسافات أو رموز shell)")
			}
		}
	}
	return pr
}

// rpGlob matches a slash-separated path against a glob. "**" matches any
// number of path segments, "*" and "?" stay inside one segment.
func rpGlob(pattern, p string) bool {
	return rpSegs(strings.Split(pattern, "/"), strings.Split(p, "/"))
}

func rpSegs(pat, parts []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			for len(pat) > 1 && pat[1] == "**" {
				pat = pat[1:]
			}
			if len(pat) == 1 {
				return true
			}
			for i := 0; i <= len(parts); i++ {
				if rpSegs(pat[1:], parts[i:]) {
					return true
				}
			}
			return false
		}
		if len(parts) == 0 {
			return false
		}
		ok, err := filepath.Match(pat[0], parts[0])
		if err != nil || !ok {
			return false
		}
		pat, parts = pat[1:], parts[1:]
	}
	return len(parts) == 0
}

func rpCleanPath(p string) (string, bool) {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	if p == "" || strings.HasPrefix(p, "/") || (len(p) > 1 && p[1] == ':') {
		return "", false
	}
	var out []string
	for _, s := range strings.Split(p, "/") {
		switch s {
		case "", ".":
		case "..":
			return "", false
		default:
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return "", false
	}
	return strings.Join(out, "/"), true
}

// rpCommandWords returns the first word of each shell segment, or ok=false
// when the command uses substitution we cannot judge safely.
func rpCommandWords(cmd string) ([]string, bool) {
	if strings.ContainsAny(cmd, "`\n") || strings.Contains(cmd, "$(") {
		return nil, false
	}
	seg := strings.NewReplacer("&&", ";", "||", ";", "|", ";", "&", ";").Replace(cmd)
	var words []string
	for _, s := range strings.Split(seg, ";") {
		f := strings.Fields(s)
		if len(f) == 0 {
			continue
		}
		words = append(words, filepath.Base(f[0]))
	}
	return words, len(words) > 0
}

// RoleCheck decides whether role may do action on path. For action "run" the
// path is the command line. files is the number of files in the change so far
// (0 when unknown, then the MaxFiles cap is not applied).
func RoleCheck(f RoleFile, found bool, role, action, path string, files int) RoleDecision {
	if !rpActions[action] {
		return RoleDecision{Allow: false, Reason: "الفعل \"" + action + "\" مش معروف. المتاح: read, write, delete, run, commit."}
	}
	if !found || len(f.Roles) == 0 {
		return RoleDecision{Allow: true, Neutral: true, Reason: "لسه مفيش قواعد أدوار متظبطة، فالسماح هو الافتراضي. ابعت POST على /api/roles لو عايز تقيّد."}
	}
	r, ok := f.Roles[role]
	if !ok {
		return RoleDecision{Allow: true, Neutral: true, Reason: "الدور " + role + " ملوش قواعد في roles.json، فالسماح هو الافتراضي."}
	}
	if r.MaxFiles > 0 && files > r.MaxFiles && (action == "write" || action == "delete" || action == "commit") {
		return RoleDecision{Reason: "الدور " + role + " أقصى عدد ملفات في التغيير " + strconv.Itoa(r.MaxFiles) + " والتغيير ده فيه " + strconv.Itoa(files) + "."}
	}
	switch action {
	case "read":
		return rpGlobCheck(r, role, action, path)
	case "write", "delete":
		if r.ReadOnly {
			return RoleDecision{Reason: "الدور " + role + " read-only، مينفعش " + rpActionAr(action) + "."}
		}
		return rpGlobCheck(r, role, action, path)
	case "commit":
		if r.ReadOnly {
			return RoleDecision{Reason: "الدور " + role + " read-only، مينفعش commit."}
		}
		return RoleDecision{Allow: true, Reason: "الـ commit مسموح للدور " + role + "."}
	}
	// run
	if r.ReadOnly && len(r.AllowedCommands) == 0 {
		return RoleDecision{Reason: "الدور " + role + " read-only ومفيش أوامر مسموحة ليه."}
	}
	if len(r.AllowedCommands) == 0 {
		return RoleDecision{Allow: true, Reason: "مفيش قايمة أوامر للدور " + role + "، فالتشغيل مسموح."}
	}
	words, ok := rpCommandWords(path)
	if !ok {
		return RoleDecision{Reason: "الأمر فيه command substitution أو مش واضح، ومينفعش نتأكد منه مقابل قايمة الأوامر المسموحة."}
	}
	for _, w := range words {
		okw := false
		for _, a := range r.AllowedCommands {
			if a == w {
				okw = true
			}
		}
		if !okw {
			return RoleDecision{Reason: "الأمر " + w + " مش في قايمة الأوامر المسموحة للدور " + role + " (" + strings.Join(r.AllowedCommands, ", ") + ")."}
		}
	}
	return RoleDecision{Allow: true, Reason: "الأمر مسموح للدور " + role + "."}
}

func rpActionAr(a string) string {
	if a == "delete" {
		return "حذف ملفات"
	}
	return "كتابة ملفات"
}

func rpGlobCheck(r RoleRule, role, action, path string) RoleDecision {
	cp, ok := rpCleanPath(path)
	if !ok {
		return RoleDecision{Reason: "المسار \"" + path + "\" لازم يبقى نسبي جوه المشروع ومن غير .."}
	}
	if len(r.AllowedGlobs) == 0 {
		return RoleDecision{Allow: true, Reason: "مفيش أنماط ملفات متقيدة للدور " + role + "، فالمسار مسموح."}
	}
	for _, gl := range r.AllowedGlobs {
		if rpGlob(gl, cp) {
			return RoleDecision{Allow: true, Reason: "المسار " + cp + " مطابق للنمط " + gl + "."}
		}
	}
	return RoleDecision{Reason: "المسار " + cp + " مش مطابق لأي نمط مسموح للدور " + role + " (" + strings.Join(r.AllowedGlobs, ", ") + ")."}
}

func (g *Gateway) registerRoleperm(mux *http.ServeMux) {
	mux.HandleFunc("/api/roles", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			var f RoleFile
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&f); err != nil {
				jsonOut(w, map[string]any{"ok": false, "hint": "الـ JSON مش مفهوم. الشكل: {\"roles\":{\"reviewer\":{\"read_only\":true,\"allowed_globs\":[\"**/*.go\"]}}}"})
				return
			}
			if pr := RoleValidate(f); len(pr) > 0 {
				jsonOut(w, map[string]any{"ok": false, "hint": "في حاجات محتاجة تتظبط قبل الحفظ.", "problems": pr})
				return
			}
			b, _ := json.MarshalIndent(f, "", "  ")
			rpMu.Lock()
			err := os.MkdirAll(g.P.Data(), 0o755)
			if err == nil {
				err = os.WriteFile(g.rpPath(), b, 0o644)
			}
			rpMu.Unlock()
			if err != nil {
				jsonOut(w, map[string]any{"ok": false, "hint": "مقدرناش نحفظ roles.json: " + err.Error()})
				return
			}
			jsonOut(w, map[string]any{"ok": true, "summary": "اتحفظت قواعد " + strconv.Itoa(len(f.Roles)) + " أدوار.", "roles": f.Roles})
			return
		}
		f, found, err := g.rpLoad()
		if err != nil {
			jsonOut(w, map[string]any{"ok": false, "hint": "ملف roles.json مش مقروء (" + err.Error() + "). صلّح الـ JSON أو ابعت POST بنسخة جديدة."})
			return
		}
		if !found {
			jsonOut(w, map[string]any{"ok": true, "found": false, "known_roles": rpRoleNames, "hint": "مفيش قواعد أدوار لسه، والسماح هو الافتراضي. ابعت POST بالقواعد لو عايز تقيّد."})
			return
		}
		jsonOut(w, map[string]any{"ok": true, "found": true, "known_roles": rpRoleNames, "roles": f.Roles})
	})
	mux.HandleFunc("/api/roles/check", func(w http.ResponseWriter, r *http.Request) {
		q := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
		role, action := q("role"), q("action")
		if role == "" || action == "" {
			jsonOut(w, map[string]any{"ok": false, "hint": "ابعت role و action و path (للأمر استخدم action=run و path=الأمر)، و files اختياري."})
			return
		}
		files, _ := strconv.Atoi(q("files"))
		f, found, err := g.rpLoad()
		if err != nil {
			jsonOut(w, map[string]any{"ok": false, "hint": "ملف roles.json مش مقروء (" + err.Error() + ")."})
			return
		}
		d := RoleCheck(f, found, role, action, r.FormValue("path"), files)
		jsonOut(w, map[string]any{"ok": true, "allow": d.Allow, "reason": d.Reason, "neutral": d.Neutral})
	})
}
