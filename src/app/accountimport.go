package app

// D13: import accounts from a CSV/txt file. Line format:
//   provider,label,key     (label may be empty)
// Default is a preview (dry run). Keys are never echoed back. No network call is
// made on import, refresh the model list afterwards from the app.

import (
	"bufio"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type sdImpRow struct {
	Line     int    `json:"line"`
	Provider string `json:"provider"`
	Label    string `json:"label"`
	Status   string `json:"status"` // ok | duplicate | error
	Why      string `json:"why,omitempty"`
	key      string
}

func sdParseAccounts(text string, provs map[string]bool, have map[string]bool) []sdImpRow {
	var out []sdImpRow
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 1<<20), 4<<20)
	n := 0
	seen := map[string]bool{}
	for sc.Scan() {
		n++
		ln := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		sep := ","
		if !strings.Contains(ln, ",") {
			sep = "\t"
		}
		parts := strings.Split(ln, sep)
		for i := range parts {
			parts[i] = strings.Trim(strings.TrimSpace(parts[i]), `"`)
		}
		if n == 1 && strings.EqualFold(parts[0], "provider") {
			continue
		}
		r := sdImpRow{Line: n}
		if len(parts) < 3 {
			r.Status, r.Why = "error", "السطر لازم يبقى provider,label,key"
			out = append(out, r)
			continue
		}
		r.Provider, r.Label, r.key = parts[0], parts[1], parts[2]
		switch {
		case !provs[r.Provider]:
			r.Status, r.Why = "error", "المزود ده مش معروف: "+r.Provider
		case len(r.key) < 8:
			r.Status, r.Why = "error", "المفتاح قصير أوي"
		case have[r.Provider+"\x00"+r.key] || seen[r.Provider+"\x00"+r.key]:
			r.Status, r.Why = "duplicate", "المفتاح ده موجود قبل كده"
		default:
			r.Status = "ok"
			seen[r.Provider+"\x00"+r.key] = true
		}
		out = append(out, r)
	}
	return out
}

func (g *Gateway) registerAccountImport(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/accounts/import", func(w http.ResponseWriter, r *http.Request) {
		if !sdPost(w, r) {
			return
		}
		var in struct {
			Text   string
			Commit bool
		}
		if sdDecode(r, &in) != nil {
			writeErr(w, 400, "الطلب مش JSON سليم")
			return
		}
		if strings.TrimSpace(in.Text) == "" {
			sdHint(w, "الصق محتوى الملف الأول (provider,label,key في كل سطر).", nil)
			return
		}
		g.mu.Lock()
		provs := map[string]bool{}
		for _, p := range g.Providers {
			provs[p.ID] = true
		}
		have := map[string]bool{}
		for _, a := range g.Accounts {
			have[a.Provider+"\x00"+a.Key] = true
		}
		g.mu.Unlock()
		rows := sdParseAccounts(in.Text, provs, have)
		ok := 0
		for _, r := range rows {
			if r.Status == "ok" {
				ok++
			}
		}
		if in.Commit && ok > 0 {
			g.mu.Lock()
			for i, r := range rows {
				if r.Status != "ok" {
					continue
				}
				id := fmt.Sprintf("%s-%d-%d", r.Provider, time.Now().UnixNano(), i)
				label := r.Label
				if label == "" {
					label = r.Provider + " (مستورد)"
				}
				g.Accounts = append(g.Accounts, Account{ID: id, Provider: r.Provider, Label: label, Key: r.key, Enabled: true})
			}
			err := g.saveAccounts()
			g.mu.Unlock()
			if err != nil {
				writeErr(w, 500, "مقدرتش أحفظ الحسابات: "+redact(err.Error()))
				return
			}
		}
		jsonOut(w, map[string]any{"ok": true, "committed": in.Commit && ok > 0, "importable": ok, "rows": rows,
			"hint": "حدّث قائمة الموديلات بعد الاستيراد عشان الحسابات الجديدة تشتغل."})
	})
}
