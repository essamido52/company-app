package app

// D23: quick settings export/import as JSON. Never includes keys or tokens (the
// encrypted token fields are not exported and are ignored on import). Import
// only touches the whitelisted switches and is a preview unless apply=true.

import (
	"encoding/json"
	"net/http"
)

type sdSettingsDoc struct {
	RedactPII   *bool   `json:"redact_pii,omitempty"`
	SemCache    *bool   `json:"semantic_cache,omitempty"`
	UsageCount  *bool   `json:"usage_count,omitempty"`
	NightMode   *bool   `json:"night_mode,omitempty"`
	NightStart  *string `json:"night_start,omitempty"`
	NightEnd    *string `json:"night_end,omitempty"`
	DebateMode  *bool   `json:"debate_mode,omitempty"`
	DailyReport *bool   `json:"daily_report,omitempty"`
	AutoBackup  *bool   `json:"auto_backup,omitempty"`
}

func sdExportSettings(s appSettings) sdSettingsDoc {
	return sdSettingsDoc{&s.RedactPII, &s.SemCache, &s.UsageCount, &s.NightMode, &s.NightStart, &s.NightEnd, &s.DebateMode, &s.DailyReport, &s.AutoBackup}
}

// sdApplySettings applies the doc onto s and returns the names it changed.
func sdApplySettings(s *appSettings, d sdSettingsDoc) []string {
	var ch []string
	b := func(name string, dst *bool, src *bool) {
		if src != nil && *dst != *src {
			*dst = *src
			ch = append(ch, name)
		}
	}
	st := func(name string, dst *string, src *string) {
		if src != nil && *dst != *src {
			*dst = *src
			ch = append(ch, name)
		}
	}
	b("redact_pii", &s.RedactPII, d.RedactPII)
	b("semantic_cache", &s.SemCache, d.SemCache)
	b("usage_count", &s.UsageCount, d.UsageCount)
	b("night_mode", &s.NightMode, d.NightMode)
	st("night_start", &s.NightStart, d.NightStart)
	st("night_end", &s.NightEnd, d.NightEnd)
	b("debate_mode", &s.DebateMode, d.DebateMode)
	b("daily_report", &s.DailyReport, d.DailyReport)
	b("auto_backup", &s.AutoBackup, d.AutoBackup)
	return ch
}

func (g *Gateway) registerSettingsExport(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/settings/export", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="settings-export.json"`)
		jsonOut(w, map[string]any{"format": "zaynox-settings-v1", "settings": sdExportSettings(g.getSettings()), "includes_keys": false})
	})
	g.regAPI(mux, "/api/d/settings/import", func(w http.ResponseWriter, r *http.Request) {
		if !sdPost(w, r) {
			return
		}
		var in struct {
			Settings json.RawMessage `json:"settings"`
			Apply    bool            `json:"apply"`
		}
		if sdDecode(r, &in) != nil || len(in.Settings) == 0 {
			writeErr(w, 400, "الملف مش بصيغة الإعدادات")
			return
		}
		var d sdSettingsDoc
		if json.Unmarshal(in.Settings, &d) != nil {
			writeErr(w, 400, "محتوى الإعدادات مش سليم")
			return
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		next := g.settings
		changed := sdApplySettings(&next, d)
		if in.Apply && len(changed) > 0 {
			if err := writeJSON(g.P.Settings(), next); err != nil {
				writeErr(w, 500, "مقدرتش أحفظ الإعدادات")
				return
			}
			g.settings = next
		}
		jsonOut(w, map[string]any{"ok": true, "applied": in.Apply && len(changed) > 0, "changed": changed, "hint": "ده معاينة لحد ما تبعت apply=true."})
	})
}
