package app

// D19: "what's new" after an update, read from the LOCAL CHANGELOG.md
// (project root, newest section first, headings like "## 0.12.4"). No network.

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type sdChange struct {
	Version string `json:"version"`
	Body    string `json:"body"`
}

var sdChHeadRe = regexp.MustCompile(`(?m)^##\s+\[?v?([0-9][0-9A-Za-z.\-+]*)\]?.*$`)

func sdParseChangelog(md string) []sdChange {
	idx := sdChHeadRe.FindAllStringSubmatchIndex(md, -1)
	var out []sdChange
	for i, m := range idx {
		end := len(md)
		if i+1 < len(idx) {
			end = idx[i+1][0]
		}
		out = append(out, sdChange{md[m[2]:m[3]], strings.TrimSpace(md[m[1]:end])})
	}
	return out
}

// sdNewSince returns the sections newer than `seen` (everything above it in the file).
// With nothing seen yet, only the current version's section is returned.
func sdNewSince(secs []sdChange, seen, current string) []sdChange {
	if seen == current {
		return nil
	}
	if seen == "" {
		for _, s := range secs {
			if s.Version == current {
				return []sdChange{s}
			}
		}
		return nil
	}
	var out []sdChange
	for _, s := range secs {
		if s.Version == seen {
			return out
		}
		out = append(out, s)
	}
	return out
}

func (g *Gateway) registerWhatsNew(mux *http.ServeMux) {
	seenPath := filepath.Join(g.P.Data(), "whatsnew.json")
	g.regAPI(mux, "/api/d/whatsnew", func(w http.ResponseWriter, r *http.Request) {
		b, err := os.ReadFile(filepath.Join(g.P.Root, "CHANGELOG.md"))
		if err != nil {
			sdHint(w, "مفيش ملف CHANGELOG.md جنب التطبيق، فمفيش حاجة أعرضها.", map[string]any{"version": Version})
			return
		}
		var st struct{ Seen string }
		readJSON(seenPath, &st)
		news := sdNewSince(sdParseChangelog(string(b)), st.Seen, Version)
		if len(news) == 0 {
			sdHint(w, "إنت متابع آخر تحديث.", map[string]any{"version": Version})
			return
		}
		jsonOut(w, map[string]any{"ok": true, "version": Version, "sections": news})
	})
	g.regAPI(mux, "/api/d/whatsnew/seen", func(w http.ResponseWriter, r *http.Request) {
		if !sdPost(w, r) {
			return
		}
		if writeJSON(seenPath, map[string]string{"Seen": Version}) != nil {
			writeErr(w, 500, "مقدرتش أحفظ")
			return
		}
		jsonOut(w, map[string]any{"ok": true, "seen": Version})
	})
}
