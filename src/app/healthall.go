package app

// D30: unified health endpoint. Light, local checks only. It does NOT run the
// full self-check (that one sweeps every API route, so calling it from here
// would recurse) and makes no network calls.

import (
	"net/http"
	"os"
	"path/filepath"
)

type sdHealth struct {
	ID     string `json:"id"`
	Status string `json:"status"` // ok | hint | fail
	Detail string `json:"detail"`
}

func (g *Gateway) sdHealthChecks() []sdHealth {
	var out []sdHealth
	add := func(id, st, d string) { out = append(out, sdHealth{id, st, d}) }
	probe := filepath.Join(g.P.Data(), ".health-probe")
	if err := os.MkdirAll(g.P.Data(), 0o755); err == nil {
		if err := os.WriteFile(probe, []byte("x"), 0o600); err == nil {
			os.Remove(probe)
			add("data_writable", "ok", "مجلد data بيقبل الكتابة")
		} else {
			add("data_writable", "fail", "مجلد data مش بيقبل الكتابة")
		}
	} else {
		add("data_writable", "fail", "مجلد data مش موجود ومقدرتش أعمله")
	}
	g.mu.Lock()
	provs, accs, enabled := len(g.Providers), len(g.Accounts), 0
	for _, a := range g.Accounts {
		if a.Enabled {
			enabled++
		}
	}
	models := 0
	for _, m := range g.Models {
		models += len(m)
	}
	g.mu.Unlock()
	if provs == 0 {
		add("providers", "hint", "مفيش مزودين متسجلين")
	} else {
		add("providers", "ok", itoaSD(provs)+" مزود")
	}
	if enabled == 0 {
		add("accounts", "hint", "مفيش حسابات شغالة. ضيف مفتاح من الواجهة.")
	} else {
		add("accounts", "ok", itoaSD(enabled)+" حساب شغال من "+itoaSD(accs))
	}
	if models == 0 {
		add("models", "hint", "قائمة الموديلات فاضية. حدّثها.")
	} else {
		add("models", "ok", itoaSD(models)+" موديل")
	}
	if n := len(g.sdResets()); n > 0 {
		add("cooldowns", "hint", itoaSD(n)+" في cooldown دلوقتي")
	} else {
		add("cooldowns", "ok", "مفيش cooldown")
	}
	if g.Mem == nil {
		add("memory", "hint", "الذاكرة لسه مش متفتحة")
	} else if err := g.Mem.DB.Ping(); err != nil {
		add("memory", "fail", "قاعدة الذاكرة مش بترد")
	} else {
		add("memory", "ok", "قاعدة الذاكرة شغالة")
	}
	if _, err := g.sdPersonasLoad(); err != nil {
		add("personas_file", "fail", err.Error())
	} else {
		add("personas_file", "ok", "ملف personas سليم أو مش موجود")
	}
	if _, err := g.sdPromptsLoad(); err != nil {
		add("promptlib_file", "fail", err.Error())
	} else {
		add("promptlib_file", "ok", "مكتبة الـ prompts سليمة أو مش موجودة")
	}
	return out
}

func (g *Gateway) registerHealthAll(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/health", func(w http.ResponseWriter, r *http.Request) {
		cs := g.sdHealthChecks()
		fails, hints := 0, 0
		for _, c := range cs {
			switch c.Status {
			case "fail":
				fails++
			case "hint":
				hints++
			}
		}
		overall := "ok"
		if fails > 0 {
			overall = "fail"
		} else if hints > 0 {
			overall = "hint"
		}
		jsonOut(w, map[string]any{"ok": fails == 0, "overall": overall, "fails": fails, "hints": hints, "checks": cs})
	})
}
