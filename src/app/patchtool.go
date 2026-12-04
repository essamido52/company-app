package app

// C1: apply_patch tool loop. The model answers with a patch block (add, update,
// delete). We parse it, check every path stays inside the project, and apply it
// as one unit: if any file fails, nothing is written.

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
)

type scPatchHunk struct {
	Old []string
	New []string
}

type scPatchOp struct {
	Kind  string // "add", "update", "delete"
	Path  string
	Lines []string
	Hunks []scPatchHunk
}

type scPatchResult struct {
	Path  string `json:"path"`
	Op    string `json:"op"`
	Lines int    `json:"lines"`
}

const scPatchFormatHelp = `صيغة الـ patch (apply_patch) بالظبط كده:

*** Begin Patch
*** Add File: path/inside/project.go
+سطر جديد
+سطر تاني
*** Update File: path/inside/project.go
@@
 سطر موجود زي ما هو
-السطر القديم
+السطر الجديد
*** Delete File: path/inside/project.go
*** End Patch

قواعد: المسار دايمًا نسبي جوه المشروع، وممنوع أي مسار بره المشروع.
في التحديث لازم السطور القديمة تكون مطابقة للملف الحالي بالظبط، وإلا الـ patch كله بيترفض.`

// scParsePatch reads the patch block out of a model reply. Text outside the
// Begin/End markers is ignored, so the model can explain around the patch.
func scParsePatch(reply string) ([]scPatchOp, error) {
	var ops []scPatchOp
	var cur *scPatchOp
	var hunk *scPatchHunk
	inBlock := false
	flushHunk := func() {
		if cur != nil && hunk != nil {
			cur.Hunks = append(cur.Hunks, *hunk)
			hunk = nil
		}
	}
	flushOp := func() error {
		flushHunk()
		if cur == nil {
			return nil
		}
		switch cur.Kind {
		case "add":
			if len(cur.Lines) == 0 {
				return errors.New("ملف جديد من غير أي سطر: " + cur.Path)
			}
		case "update":
			if len(cur.Hunks) == 0 {
				return errors.New("تحديث من غير أي تغيير: " + cur.Path)
			}
		case "delete":
		default:
			return errors.New("أمر patch مش معروف: " + cur.Kind)
		}
		ops = append(ops, *cur)
		cur = nil
		return nil
	}
	for _, raw := range strings.Split(strings.ReplaceAll(reply, "\r\n", "\n"), "\n") {
		line := strings.TrimRight(raw, " \t")
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "*** Begin Patch"):
			inBlock = true
			continue
		case strings.HasPrefix(trimmed, "*** End Patch"):
			if err := flushOp(); err != nil {
				return nil, err
			}
			inBlock = false
			continue
		}
		if !inBlock {
			continue
		}
		lower := strings.ToLower(trimmed)
		switch {
		case strings.HasPrefix(lower, "*** add file:"):
			if err := flushOp(); err != nil {
				return nil, err
			}
			cur = &scPatchOp{Kind: "add", Path: strings.TrimSpace(trimmed[len("*** add file:"):])}
		case strings.HasPrefix(lower, "*** update file:"):
			if err := flushOp(); err != nil {
				return nil, err
			}
			cur = &scPatchOp{Kind: "update", Path: strings.TrimSpace(trimmed[len("*** update file:"):])}
		case strings.HasPrefix(lower, "*** delete file:"):
			if err := flushOp(); err != nil {
				return nil, err
			}
			cur = &scPatchOp{Kind: "delete", Path: strings.TrimSpace(trimmed[len("*** delete file:"):])}
		case strings.HasPrefix(trimmed, "@@"):
			if cur == nil || cur.Kind != "update" {
				return nil, errors.New("سطر @@ بره تحديث ملف")
			}
			flushHunk()
			hunk = &scPatchHunk{}
		case strings.HasPrefix(trimmed, "\\"):
			continue // "no newline at end of file" marker
		default:
			if cur == nil {
				continue
			}
			switch cur.Kind {
			case "add":
				if strings.HasPrefix(line, "+") {
					cur.Lines = append(cur.Lines, line[1:])
				} else if trimmed == "" {
					cur.Lines = append(cur.Lines, "")
				}
			case "update":
				if hunk == nil {
					hunk = &scPatchHunk{}
				}
				switch {
				case strings.HasPrefix(line, "+"):
					hunk.New = append(hunk.New, line[1:])
				case strings.HasPrefix(line, "-"):
					hunk.Old = append(hunk.Old, line[1:])
					hunk.New = append(hunk.New, "")
				case strings.HasPrefix(line, " "):
					hunk.Old = append(hunk.Old, line[1:])
					hunk.New = append(hunk.New, line[1:])
				}
			}
		}
	}
	if inBlock {
		return nil, errors.New("الـ patch مفتوح ومش مقفول، لازم ينتهي بـ *** End Patch")
	}
	if err := flushOp(); err != nil {
		return nil, err
	}
	if len(ops) == 0 {
		return nil, errors.New("مفيش أي patch في الرد (محتاج *** Begin Patch)")
	}
	return ops, nil
}

// scApplyHunks replaces each old block with its new block, in order. Every block
// must match exactly once, otherwise the whole file is refused.
func scApplyHunks(before []string, hunks []scPatchHunk) ([]string, error) {
	out := append([]string(nil), before...)
	for _, h := range hunks {
		if len(h.Old) == 0 {
			return nil, errors.New("تغيير من غير سطور قديمة")
		}
		at := -1
		for i := 0; i+len(h.Old) <= len(out); i++ {
			ok := true
			for j := range h.Old {
				if out[i+j] != h.Old[j] {
					ok = false
					break
				}
			}
			if ok {
				at = i
				break
			}
		}
		if at < 0 {
			return nil, errors.New("السطور القديمة مش موجودة في الملف زي ما هي، اقرا الملف تاني وابعت الـ patch من جديد")
		}
		repl := scHunkNewLines(h)
		next := append([]string(nil), out[:at]...)
		next = append(next, repl...)
		next = append(next, out[at+len(h.Old):]...)
		out = next
	}
	return out, nil
}

// scHunkNewLines returns the resulting lines of a hunk, blank lines included.
func scHunkNewLines(h scPatchHunk) []string {
	res := make([]string, 0, len(h.New))
	res = append(res, h.New...)
	return res
}

// scApplyPatch applies the operations under root. Nothing is written unless every
// operation succeeds, and any path outside root fails the whole patch.
func scApplyPatch(root string, ops []scPatchOp) ([]scPatchResult, error) {
	type pending struct {
		full string
		body []byte
		mode os.FileMode
		del  bool
	}
	var plan []pending
	var results []scPatchResult
	seen := map[string]bool{}
	for _, op := range ops {
		full, err := scSafeRel(root, op.Path)
		if err != nil {
			return nil, err
		}
		if seen[full] {
			return nil, errors.New("نفس الملف اتعدل مرتين في نفس الـ patch: " + op.Path)
		}
		seen[full] = true
		switch op.Kind {
		case "add":
			if _, err := os.Stat(full); err == nil {
				return nil, errors.New("الملف موجود بالفعل، استخدم update: " + op.Path)
			}
			body := strings.Join(op.Lines, "\n") + "\n"
			plan = append(plan, pending{full: full, body: []byte(body), mode: 0o644})
			results = append(results, scPatchResult{Path: op.Path, Op: "add", Lines: len(op.Lines)})
		case "update":
			raw, err := os.ReadFile(full)
			if err != nil {
				return nil, fmt.Errorf("مش لاقي الملف %s: %w", op.Path, err)
			}
			// a Windows file with CRLF must come back with CRLF: rewriting every line
			// ending made a one-line edit show up as a whole-file change in git
			nl := "\n"
			if strings.Contains(string(raw), "\r\n") {
				nl = "\r\n"
			}
			before := strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n"), "\n")
			after, err := scApplyHunks(before, op.Hunks)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", op.Path, err)
			}
			st, _ := os.Stat(full)
			mode := os.FileMode(0o644)
			if st != nil {
				mode = st.Mode().Perm()
			}
			plan = append(plan, pending{full: full, body: []byte(strings.Join(after, nl) + nl), mode: mode})
			results = append(results, scPatchResult{Path: op.Path, Op: "update", Lines: len(after)})
		case "delete":
			if _, err := os.Stat(full); err != nil {
				return nil, errors.New("مفيش ملف بالاسم ده علشان يتمسح: " + op.Path)
			}
			plan = append(plan, pending{full: full, del: true})
			results = append(results, scPatchResult{Path: op.Path, Op: "delete"})
		default:
			return nil, errors.New("أمر patch مش معروف: " + op.Kind)
		}
	}
	for _, p := range plan {
		if p.del {
			if err := os.Remove(p.full); err != nil {
				return nil, err
			}
			continue
		}
		if err := scWriteAtomic(p.full, p.body, p.mode); err != nil {
			return nil, err
		}
	}
	return results, nil
}

func (g *Gateway) handlePatchApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	var in struct {
		Project string `json:"project"`
		Patch   string `json:"patch"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	dir, err := scProjectDir(g, in.Project)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	ops, err := scParsePatch(in.Patch)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	results, err := scApplyPatch(dir, ops)
	if err != nil {
		writeErr(w, 400, "الـ patch اترفض ومفيش أي حاجة اتكتبت: "+err.Error())
		return
	}
	jsonOut(w, map[string]any{"ok": true, "applied": len(results), "files": results, "message": fmt.Sprintf("اتطبق %d تعديل على المشروع %s", len(results), in.Project)})
}

func (g *Gateway) handlePatchFormat(w http.ResponseWriter, r *http.Request) {
	jsonOut(w, map[string]any{"format": scPatchFormatHelp, "markers": []string{"*** Begin Patch", "*** Add File:", "*** Update File:", "*** Delete File:", "*** End Patch"}})
}
