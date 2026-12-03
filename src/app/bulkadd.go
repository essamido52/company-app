package app

// C23: paste several account keys at once and add them in one go. Every line is
// checked before anything is saved: an unknown provider or a duplicate key is
// reported, not added.

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
)

type scBulkLine struct {
	Provider string `json:"provider"`
	Label    string `json:"label"`
	Key      string `json:"key"`
	Line     int    `json:"line"`
}

type scBulkSkipped struct {
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

// scParseBulkKeys reads lines like:
//
//	groq | حساب 1 | gsk_xxx
//	groq,حساب 2,gsk_yyy
//	groq: gsk_zzz
//
// A line starting with # is a comment. Blank lines are ignored.
func scParseBulkKeys(text string) ([]scBulkLine, []scBulkSkipped) {
	var out []scBulkLine
	var skipped []scBulkSkipped
	seen := map[string]bool{}
	for i, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		n := i + 1
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var parts []string
		switch {
		case strings.Contains(line, "|"):
			parts = strings.Split(line, "|")
		case strings.Contains(line, ","):
			parts = strings.Split(line, ",")
		case strings.Contains(line, ":"):
			parts = strings.SplitN(line, ":", 2)
		default:
			skipped = append(skipped, scBulkSkipped{n, "السطر مش فيه provider ولا فاصل"})
			continue
		}
		for j := range parts {
			parts[j] = strings.TrimSpace(parts[j])
		}
		prov := strings.ToLower(parts[0])
		var label, key string
		switch len(parts) {
		case 2:
			key = parts[1]
		default:
			label, key = parts[1], parts[2]
		}
		if prov == "" {
			skipped = append(skipped, scBulkSkipped{n, "اسم الـ provider فاضي"})
			continue
		}
		if key == "" {
			skipped = append(skipped, scBulkSkipped{n, "المفتاح فاضي"})
			continue
		}
		h := sha256.Sum256([]byte(key))
		fp := hex.EncodeToString(h[:8])
		if seen[fp] {
			skipped = append(skipped, scBulkSkipped{n, "المفتاح مكرر في نفس النص"})
			continue
		}
		seen[fp] = true
		if label == "" {
			label = prov + " " + scItoa(len(out)+1)
		}
		out = append(out, scBulkLine{Provider: prov, Label: label, Key: key, Line: n})
	}
	return out, skipped
}

func scKeyFingerprint(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:8])
}

// scBulkAdd checks each parsed line against the providers we have and adds the
// good ones. With dryRun it only reports what would happen.
func (g *Gateway) scBulkAdd(text string, dryRun bool) (added []Account, skipped []scBulkSkipped, err error) {
	lines, skipped := scParseBulkKeys(text)
	if len(lines) == 0 {
		return nil, skipped, nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	known := map[string]bool{}
	for _, p := range g.Providers {
		known[p.ID] = true
	}
	have := map[string]bool{}
	for _, a := range g.Accounts {
		have[scKeyFingerprint(a.Key)] = true
	}
	for _, ln := range lines {
		if !known[ln.Provider] {
			skipped = append(skipped, scBulkSkipped{ln.Line, "الـ provider " + ln.Provider + " مش موجود في الإعدادات"})
			continue
		}
		fp := scKeyFingerprint(ln.Key)
		if have[fp] {
			skipped = append(skipped, scBulkSkipped{ln.Line, "المفتاح مضاف بالفعل"})
			continue
		}
		have[fp] = true
		acc := Account{
			ID:       ln.Provider + "-" + fp,
			Provider: ln.Provider,
			Label:    ln.Label,
			Key:      ln.Key,
			Enabled:  true,
		}
		added = append(added, acc)
	}
	if dryRun || len(added) == 0 {
		return added, skipped, nil
	}
	g.Accounts = append(g.Accounts, added...)
	if err := g.saveAccounts(); err != nil {
		g.Accounts = g.Accounts[:len(g.Accounts)-len(added)]
		return nil, skipped, err
	}
	return added, skipped, nil
}

func (g *Gateway) handleBulkAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		jsonOut(w, map[string]any{"ok": true, "hint": "الصق المفاتيح في POST، كل سطر: provider | اسم | مفتاح"})
		return
	}
	var in struct {
		Text   string `json:"text"`
		DryRun bool   `json:"dry_run"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Text) == "" {
		writeErr(w, 400, "مفيش نص فيه مفاتيح")
		return
	}
	added, skipped, err := g.scBulkAdd(in.Text, in.DryRun)
	if err != nil {
		writeErr(w, 400, "مقدرتش أحفظ الحسابات: "+err.Error())
		return
	}
	out := map[string]any{"ok": true, "dry_run": in.DryRun, "added": len(added), "skipped": skipped}
	var names []string
	for _, a := range added {
		names = append(names, a.Provider+"/"+a.Label)
	}
	out["added_list"] = names
	if in.DryRun {
		out["message"] = "دي تجربة بس، مفيش أي حساب اتحفظ."
	} else {
		out["message"] = "اتضاف " + scItoa(len(added)) + " حساب"
	}
	jsonOut(w, out)
}
