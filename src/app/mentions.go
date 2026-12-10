package app

// H4-1: @-mentions in a chat message. The user writes @file <path>,
// @folder <path>, @url <link> or @diff <path> inside the message text. This
// file parses them, checks every file/folder/diff path against the project on
// disk, and builds one compact context block (hard cap 20,000 chars) that can
// be dropped into the prompt. Anything that does not resolve becomes a neutral
// hint, never a red error.
//
// Mentions are parsing plus local reading only: @url is recorded as a
// reference and is NOT fetched (no network without an explicit opt-in item).

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	h4MentionCap     = 20000 // hard cap for the whole context block, in chars
	h4EntryCap       = 6000  // cap per file/diff body before truncation
	h4FolderMaxItems = 200   // max paths a folder mention lists
)

// h4Mention is one parsed mention and what happened when it was checked.
type h4Mention struct {
	Kind   string `json:"kind"`   // file | folder | url | diff
	Value  string `json:"value"`  // path or link as written
	Status string `json:"status"` // ok | missing | invalid
	Hint   string `json:"hint,omitempty"`
}

type h4CtxEntry struct {
	Label string
	Body  string
}

// h4MentionKinds is the closed set the parser recognizes; any other @word is
// left alone (it is probably a person, not a mention).
var h4MentionKinds = map[string]bool{"file": true, "folder": true, "url": true, "diff": true}

// h4ParseMentions is a pure function: text in, mentions out, no disk, no net.
// Accepted forms: @file path, @file:path, @url https://..., and quoted values
// like @file "docs/my file.txt".
func h4ParseMentions(text string) []h4Mention {
	var out []h4Mention
	seen := map[string]bool{}
	i := 0
	for i < len(text) {
		at := strings.IndexByte(text[i:], '@')
		if at < 0 {
			break
		}
		i += at + 1
		start := i
		for i < len(text) && (text[i] >= 'a' && text[i] <= 'z' || text[i] >= 'A' && text[i] <= 'Z') {
			i++
		}
		kind := strings.ToLower(text[start:i])
		if !h4MentionKinds[kind] {
			continue
		}
		if i < len(text) && text[i] == ':' {
			i++
		} else if i < len(text) && (text[i] == ' ' || text[i] == '\t') {
			for i < len(text) && (text[i] == ' ' || text[i] == '\t') {
				i++
			}
		} else {
			continue // @file with no value glued on is not a usable mention
		}
		var val string
		if i < len(text) && text[i] == '"' {
			i++
			end := strings.IndexByte(text[i:], '"')
			if end < 0 {
				continue
			}
			val = text[i : i+end]
			i += end + 1
		} else {
			end := i
			for end < len(text) && text[end] != ' ' && text[end] != '\t' && text[end] != '\n' && text[end] != '\r' {
				end++
			}
			val = text[i:end]
			i = end
		}
		val = strings.TrimSpace(val)
		if val == "" {
			continue
		}
		key := kind + "|" + val
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, h4Mention{Kind: kind, Value: val})
	}
	return out
}

// h4ResolveMentions checks the parsed mentions against the project folder and
// builds the context block. dir must already be a verified project folder.
func h4ResolveMentions(dir string, ms []h4Mention) ([]h4Mention, string, bool) {
	var entries []h4CtxEntry
	for k := range ms {
		m := &ms[k]
		switch m.Kind {
		case "url":
			u, err := url.Parse(m.Value)
			if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
				m.Status = "invalid"
				m.Hint = "اللينك ده مش واضح: " + m.Value
				continue
			}
			m.Status = "ok"
			entries = append(entries, h4CtxEntry{Label: "@url " + m.Value, Body: "لينك مرجعي من المستخدم (مش بيتجاب من النت): " + m.Value})
		case "file", "diff":
			full, err := scSafeRel(dir, m.Value)
			if err != nil {
				m.Status = "invalid"
				m.Hint = "مسار خارج المشروع مرفوض: " + m.Value
				continue
			}
			st, err := os.Stat(full)
			if err != nil || st.IsDir() {
				m.Status = "missing"
				m.Hint = "الملف ده مش موجود جوه المشروع: " + m.Value
				continue
			}
			body, truncated := h4ReadCapped(full, h4EntryCap)
			rel := scRelSlash(dir, full)
			label := "@" + m.Kind + " " + rel
			if truncated {
				body += "\n[... قُصّ عشان حجم الملف كبير]"
			}
			m.Status = "ok"
			entries = append(entries, h4CtxEntry{Label: label, Body: body})
		case "folder":
			full, err := scSafeRel(dir, m.Value)
			if err != nil {
				m.Status = "invalid"
				m.Hint = "مسار خارج المشروع مرفوض: " + m.Value
				continue
			}
			st, err := os.Stat(full)
			if err != nil || !st.IsDir() {
				m.Status = "missing"
				m.Hint = "الفولدر ده مش موجود جوه المشروع: " + m.Value
				continue
			}
			listing := h4FolderListing(full, dir)
			m.Status = "ok"
			entries = append(entries, h4CtxEntry{Label: "@folder " + scRelSlash(dir, full), Body: listing})
		}
	}
	block, capped := h4BuildContext(entries)
	return ms, block, capped
}

// h4ReadCapped reads a text file up to cap runes.
func h4ReadCapped(path string, cap int) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	s := strings.TrimRight(string(b), "\r\n")
	if utf8.RuneCountInString(s) <= cap {
		return s, false
	}
	r := []rune(s)
	return string(r[:cap]), true
}

// h4FolderListing is a compact, sorted, project-relative listing of a folder,
// skipping VCS and dependency noise.
func h4FolderListing(dir, root string) string {
	var paths []string
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if d != nil && scLinkType(d.Type()) { // never read through a symlink or junction
			return nil
		}
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != dir && (name == ".git" || name == "node_modules" || name == "vendor" || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		paths = append(paths, scRelSlash(root, p))
		if len(paths) >= h4FolderMaxItems {
			return filepath.SkipAll
		}
		return nil
	})
	sort.Strings(paths)
	if len(paths) == 0 {
		return "(فولدر فاضي)"
	}
	body := strings.Join(paths, "\n")
	if len(paths) == h4FolderMaxItems {
		body += "\n[... اتوقف عند " + strconv.Itoa(h4FolderMaxItems) + " مسار]"
	}
	return body
}

// h4BuildContext packs the entries into one block under the 20k char cap.
func h4BuildContext(entries []h4CtxEntry) (string, bool) {
	if len(entries) == 0 {
		return "", false
	}
	var sb strings.Builder
	sb.WriteString("[mentions: سياق مرفق من رسالة المستخدم]\n")
	capped := false
	for _, e := range entries {
		chunk := "\n=== " + e.Label + " ===\n" + e.Body + "\n"
		if utf8.RuneCountInString(sb.String())+utf8.RuneCountInString(chunk) > h4MentionCap {
			room := h4MentionCap - utf8.RuneCountInString(sb.String())
			if room > 64 {
				r := []rune(chunk)
				sb.WriteString(string(r[:room-40]))
				sb.WriteString("\n[... قُصّ عشان سقف 20 ألف حرف]\n")
			}
			capped = true
			break
		}
		sb.WriteString(chunk)
	}
	return sb.String(), capped
}

// handleH4MentionsParse: POST {"text": "...", "project": "name"}. Answers with
// the parsed mentions, their status, and the ready context block.
func (g *Gateway) handleH4MentionsParse(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST بس للـ endpoint ده")
		return
	}
	var in struct {
		Text    string `json:"text"`
		Project string `json:"project"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	project := strings.TrimSpace(in.Project)
	if !scValidProject(project) {
		jsonOut(w, scNeutral("ابعت اسم المشروع (عربي أو إنجليزي، أرقام، و- أو _ أو مسافة) عشان أتحقق من الملفات جواه.", "missing or invalid project"))
		return
	}
	dir, err := scProjectDir(g, project)
	if err != nil {
		jsonOut(w, scNeutral(err.Error(), "invalid project"))
		return
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		jsonOut(w, scNeutral("المشروع "+project+" مش موجود عندي لسه.", "project not found"))
		return
	}
	ms := h4ParseMentions(in.Text)
	if len(ms) == 0 {
		jsonOut(w, map[string]any{
			"ok":      false,
			"project": project,
			"hint":    "مفيش @file أو @folder أو @url أو @diff في النص. اكتبهم كده: @file app/main.go",
			"hint_en": "no mentions found",
		})
		return
	}
	resolved, block, capped := h4ResolveMentions(dir, ms)
	jsonOut(w, map[string]any{
		"ok":       true,
		"project":  project,
		"mentions": resolved,
		"context":  block,
		"chars":    utf8.RuneCountInString(block),
		"capped":   capped,
	})
}

// registerH4 wires every stream H4 endpoint; the merger adds one line in
// extras.go: g.registerH4(mux). GET /api/websearch is method-scoped on purpose:
// stream C keeps its wider /api/websearch pattern untouched, and the more
// specific GET pattern serves the upgraded handler without editing stream C.
func (g *Gateway) registerH4(mux *http.ServeMux) {
	g.regAPI(mux, "/api/mentions/parse", g.handleH4MentionsParse)
	g.regAPI(mux, "/api/websearch", g.handleH4WebSearch)
	g.regAPI(mux, "/api/websearch/status", g.handleH4WebSearchStatus)
}
