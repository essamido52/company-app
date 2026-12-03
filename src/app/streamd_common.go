package app

// Stream D shared helpers. Everything here is prefixed "sd" so it cannot clash
// with another stream's files. Stdlib only, no network, no telemetry.

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func sdPost(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "الزرار ده بيشتغل بـ POST بس")
		return false
	}
	return true
}

func sdDecode(r *http.Request, v any) error {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 8<<20)).Decode(v)
}

// sdHint answers a neutral "nothing configured yet" state (200, not an error).
func sdHint(w http.ResponseWriter, hint string, extra map[string]any) {
	out := map[string]any{"ok": true, "empty": true, "hint": hint}
	for k, v := range extra {
		out[k] = v
	}
	jsonOut(w, out)
}

func (g *Gateway) sdProjectDir(w http.ResponseWriter, name string) (string, bool) {
	if !projectNameRe.MatchString(name) {
		writeErr(w, 400, "اسم المشروع مش سليم")
		return "", false
	}
	dir := filepath.Join(g.P.Root, "projects", name)
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		writeErr(w, 404, "المشروع مش موجود")
		return "", false
	}
	return dir, true
}

// sdSkipDir lists folders no scan should enter.
func sdSkipDir(n string) bool {
	switch n {
	case ".git", "node_modules", "vendor", "venv", ".venv", "__pycache__", "dist", "build", ".idea", ".next":
		return true
	}
	return false
}

// sdWalk visits regular files of a project (skipping sdSkipDir and symlinks).
func sdWalk(root string, fn func(path, rel string, size int64)) {
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root && sdSkipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 || !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		fn(p, filepath.ToSlash(rel), info.Size())
		return nil
	})
}

// sdIsText is a cheap binary check on the first bytes.
func sdIsText(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 2048)
	n, _ := f.Read(buf)
	for _, b := range buf[:n] {
		if b == 0 {
			return false
		}
	}
	return true
}

// sdLogRows reads the gateway request logs of the last `days` days (today included).
func (g *Gateway) sdLogRows(days int) []logEntry {
	var out []logEntry
	for i := days - 1; i >= 0; i-- {
		p := filepath.Join(g.P.Logs(), "gateway-"+g.now().AddDate(0, 0, -i).Format("2006-01-02")+".jsonl")
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 8<<20)
		for sc.Scan() {
			var e logEntry
			if json.Unmarshal(sc.Bytes(), &e) == nil {
				out = append(out, e)
			}
		}
		f.Close()
	}
	return out
}

func sdSortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// sdTokens is a rough token estimate (about 4 characters per token). It is an
// estimate only, never a billing number.
func sdTokens(s string) int { return (len([]rune(s)) + 3) / 4 }

func sdClip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func (g *Gateway) sdNow() time.Time { return g.now() }

func sdTrim(s string) string { return strings.TrimSpace(s) }

func sdSortedStrings(s []string) []string {
	out := append([]string(nil), s...)
	sort.Strings(out)
	return out
}

// itoaSD was defined in projectsecrets.go, which was dropped as a duplicate of
// stream F secretscan. The small helper stays here for the files that use it.
func itoaSD(n int) string { return strconv.Itoa(n) }
