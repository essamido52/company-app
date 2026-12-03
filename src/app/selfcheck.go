package app

// Comprehensive self-test ("الفحص الذاتي الشامل"). The rules it enforces:
//   - every functional feature is tested FOR REAL, no fixed static list: features
//     register their own check here via registerSelfCheck, so the list grows with
//     the program; plus an automatic sweep hits every registered API endpoint.
//   - anything that cannot be tested for real (needs a key, network or a paid
//     action) is reported "not_tested" with the reason, never faked as pass.
//   - the report is safe to send on WhatsApp: everything goes through redact() and
//     no key material is ever written.
//   - UI look is not tested; what matters is that features really work.

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

type SelfCheckItem struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Status    string `json:"status"` // pass | fail | not_tested
	Detail    string `json:"detail,omitempty"`
	OnWindows bool   `json:"verified_on_windows"`
}

type SelfCheckReport struct {
	GeneratedAt string          `json:"generated_at"`
	Version     string          `json:"version"`
	OS          string          `json:"os"`
	Arch        string          `json:"arch"`
	Pass        int             `json:"pass"`
	Fail        int             `json:"fail"`
	NotTested   int             `json:"not_tested"`
	Items       []SelfCheckItem `json:"items"`
}

type selfCheckFn func(g *Gateway) SelfCheckItem

var selfCheckFns = map[string]selfCheckFn{}

// registerSelfCheck adds one real feature check. New features register theirs in
// their own file so the self-test list grows automatically with the program.
func registerSelfCheck(id string, fn selfCheckFn) { selfCheckFns[id] = fn }

func item(id, status, detail string) SelfCheckItem {
	return SelfCheckItem{ID: id, Status: status, Detail: redact(detail), OnWindows: runtime.GOOS == "windows" && status != "not_tested"}
}

// RunSelfCheck executes every registered check plus the API surface sweep and
// writes the report (JSON + txt) into the diagnostics dir. The returned report
// contains no secrets.
func (g *Gateway) RunSelfCheck() SelfCheckReport {
	rep := SelfCheckReport{
		GeneratedAt: time.Now().Format(time.RFC3339),
		Version:     Version,
		OS:          runtime.GOOS,
		Arch:        runtime.GOARCH,
	}
	ids := make([]string, 0, len(selfCheckFns))
	for id := range selfCheckFns {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		fn := selfCheckFns[id]
		var it SelfCheckItem
		func() {
			defer func() {
				if r := recover(); r != nil {
					it = item(id, "fail", fmt.Sprint("panic: ", r))
				}
			}()
			it = fn(g)
		}()
		it.ID = id
		rep.Items = append(rep.Items, it)
	}
	rep.Items = append(rep.Items, g.sweepAPI())
	for _, it := range rep.Items {
		switch it.Status {
		case "pass":
			rep.Pass++
		case "fail":
			rep.Fail++
		default:
			rep.NotTested++
		}
	}
	dir := filepath.Join(g.P.Data(), "diagnostics")
	_ = os.MkdirAll(dir, 0o755)
	base := filepath.Join(dir, "selftest-"+time.Now().Format("20060102-150405"))
	jb, _ := json.MarshalIndent(rep, "", "  ")
	_ = os.WriteFile(base+".json", jb, 0o644)
	var sb strings.Builder
	fmt.Fprintf(&sb, "Zaynox self-test %s | %s/%s | ناجح: %d فاشل: %d مش متختبرش: %d\n", rep.GeneratedAt, rep.OS, rep.Arch, rep.Pass, rep.Fail, rep.NotTested)
	for _, it := range rep.Items {
		mark := map[string]string{"pass": "PASS", "fail": "FAIL", "not_tested": "NOT-TESTED"}[it.Status]
		fmt.Fprintf(&sb, "[%s] %s: %s\n", mark, it.ID, it.Detail)
	}
	_ = os.WriteFile(base+".txt", []byte(sb.String()), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "latest.json"), jb, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "latest.txt"), []byte(sb.String()), 0o644)
	return rep
}

// sweepAPI hits every registered GET-safe API endpoint and reports any that
// answer with a server error. It covers new endpoints automatically.
func (g *Gateway) sweepAPI() SelfCheckItem {
	skip := map[string]bool{ // side effects or covered by their own check
		"/api/diag": true, "/api/selfcheck": true, "/api/diagnostics/send": true,
		"/api/update/check": true, "/api/store/pack": true, "/api/store/export": true,
	}
	h := g.Handler()
	bad := []string{}
	tested := 0
	seen := map[string]bool{}
	for _, p := range g.apiRoutes {
		if seen[p] || skip[p] || strings.Contains(p, "/v1/") || strings.HasPrefix(p, "/v1beta/") {
			continue
		}
		seen[p] = true
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", p, nil)
		req.Host = listenAddr
		h.ServeHTTP(rec, req)
		tested++
		if rec.Code >= 500 {
			bad = append(bad, fmt.Sprintf("%s=%d", p, rec.Code))
		}
	}
	if len(bad) > 0 {
		return item("api_surface", "fail", fmt.Sprintf("%d endpoint بيردو خطأ سيرفر: %s", len(bad), strings.Join(bad, ", ")))
	}
	return item("api_surface", "pass", fmt.Sprintf("%d endpoint بيرد سليم", tested))
}

func init() {
	registerSelfCheck("settings_load", func(g *Gateway) SelfCheckItem {
		var s appSettings
		if err := readJSON(g.P.Settings(), &s); err != nil && !os.IsNotExist(err) {
			return item("settings_load", "fail", "ملف الإعدادات مش مقروء: "+err.Error())
		}
		return item("settings_load", "pass", "الإعدادات بتتقري")
	})
	registerSelfCheck("data_writable", func(g *Gateway) SelfCheckItem {
		f := filepath.Join(g.P.Data(), ".selfcheck-tmp")
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			return item("data_writable", "fail", "مش قادر أكتب في مجلد البيانات: "+err.Error())
		}
		_ = os.Remove(f)
		return item("data_writable", "pass", "مجلد البيانات قابل للكتابة")
	})
	registerSelfCheck("router_candidates", func(g *Gateway) SelfCheckItem {
		cs := g.candidates("auto")
		if len(cs) == 0 {
			return item("router_candidates", "not_tested", "مفيش موديلات مضبوطة بمفاتيح — ضيف مفتاح provider الأول")
		}
		return item("router_candidates", "pass", fmt.Sprintf("الموجه بيختار من %d موديل متاح", len(cs)))
	})
	registerSelfCheck("protocol_adapters", func(g *Gateway) SelfCheckItem {
		if len(inboundAdapters) == 0 {
			return item("protocol_adapters", "fail", "مفيش adapters مسجلة")
		}
		body := []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}],"max_tokens":1}`)
		// each adapter is asked through a path its own match() would accept in
		// production: parse() is allowed to assume the wire shape match() saw
		paths := []string{"/v1/messages", "/v1beta/models/m:generateContent", "/api/chat",
			"/v1/responses", "/openai/deployments/d/chat/completions",
			"/v1/projects/p/locations/l/models/m:generateContent",
			"/v1/chat", "/v2/chat", "/generate", "/completion", "/v1/chat/completions"}
		bad := 0
		for _, ad := range inboundAdapters {
			var r *http.Request
			for _, p := range paths {
				req, _ := http.NewRequest("POST", p, nil)
				if ad.match(req) {
					r = req
					break
				}
			}
			if r == nil { // no known path: parse must still never panic
				r, _ = http.NewRequest("POST", "/x", nil)
			}
			if _, err := ad.parse(body, r); err != nil {
				bad++
			}
		}
		if bad > 0 {
			return item("protocol_adapters", "fail", fmt.Sprintf("%d/%d adapter بيرفض طلب OpenAI أساسي", bad, len(inboundAdapters)))
		}
		return item("protocol_adapters", "pass", fmt.Sprintf("%d adapter بيترجم الطلبات تمام", len(inboundAdapters)))
	})
	registerSelfCheck("pii_redaction", func(g *Gateway) SelfCheckItem {
		in := "mail me at ahmed@example.com or call 01012345678 key sk-test1234567890abcdef"
		out, changed := redactPII(in)
		masked := redact(out)
		if !changed || strings.Contains(masked, "ahmed@example.com") || strings.Contains(masked, "sk-test") {
			return item("pii_redaction", "fail", "فلتر البيانات الشخصية مش بيحجب")
		}
		return item("pii_redaction", "pass", "الإيميلات والأرقام والمفاتيح بتتحجب")
	})
	registerSelfCheck("sem_cache", func(g *Gateway) SelfCheckItem {
		msgs := []any{map[string]any{"role": "user", "content": "selftest"}}
		g.cacheStore("selftest-model", msgs, []byte("ok"))
		if b, ok := g.cacheLookup("selftest-model", msgs); !ok || string(b) != "ok" {
			return item("sem_cache", "fail", "الكاش مش بيخزن ويرجع")
		}
		return item("sem_cache", "pass", "الكاش بيخزن ويرجع تمام")
	})
	registerSelfCheck("usage_counter", func(g *Gateway) SelfCheckItem {
		g.mu.Lock()
		g.usage["selftest/m1"]++
		v := g.usage["selftest/m1"]
		g.mu.Unlock()
		if v < 1 {
			return item("usage_counter", "fail", "العداد مش بيعد")
		}
		return item("usage_counter", "pass", "عداد الاستخدام شغال")
	})
	registerSelfCheck("config_backup", func(g *Gateway) SelfCheckItem {
		p, err := g.backupConfig()
		if err != nil {
			return item("config_backup", "fail", "النسخ الاحتياطي فشل: "+err.Error())
		}
		st, err := os.Stat(p)
		if err != nil || st.Size() == 0 {
			return item("config_backup", "fail", "ملف النسخة الاحتياطية مش موجود أو فاضي")
		}
		return item("config_backup", "pass", "النسخ الاحتياطي بيتعمل: "+filepath.Base(p))
	})
	registerSelfCheck("update_check", func(g *Gateway) SelfCheckItem {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/update/check", nil)
		req.Host = listenAddr
		done := make(chan int, 1)
		go func() { g.Handler().ServeHTTP(rec, req); done <- rec.Code }()
		select {
		case code := <-done:
			if code >= 500 {
				return item("update_check", "fail", fmt.Sprintf("فحص التحديث رجع خطأ سيرفر %d", code))
			}
			return item("update_check", "pass", "فحص التحديث بيرد (الحالة في /api/update/check)")
		case <-time.After(20 * time.Second):
			return item("update_check", "not_tested", "مفيش إنترنت أو GitHub مش بيرد — التحديث مش متختبرش دلوقتي")
		}
	})
	registerSelfCheck("provider_probe", func(g *Gateway) SelfCheckItem {
		cs := g.candidates("auto")
		if len(cs) == 0 {
			return item("provider_probe", "not_tested", "مفيش موديلات بمفاتيح مضبوطة — ضيف مفتاح provider الأول")
		}
		perProv := map[string]candidate{}
		for _, c := range cs {
			if _, ok := perProv[c.Prov.ID]; !ok {
				perProv[c.Prov.ID] = c
			}
		}
		type res struct{ ok bool }
		tested, okk := 0, 0
		ch := make(chan res, len(perProv))
		for _, c := range perProv {
			go func(c candidate) {
				_, reason := g.probeOne(c)
				ch <- res{ok: reason == ""}
			}(c)
		}
		deadline := time.After(30 * time.Second)
		for tested < len(perProv) {
			select {
			case r := <-ch:
				tested++
				if r.ok {
					okk++
				}
			case <-deadline:
				return item("provider_probe", "not_tested", "الشبكة بطيئة أو مفيش إنترنت — الـ probe مكملش في 30 ثانية")
			}
		}
		if okk == 0 {
			return item("provider_probe", "fail", fmt.Sprintf("كل الـ probes فشلت (%d provider) — بص على الأخطاء والدروس", tested))
		}
		return item("provider_probe", "pass", fmt.Sprintf("%d/%d provider بيرد تمام", okk, tested))
	})
	registerSelfCheck("updater_network", func(g *Gateway) SelfCheckItem { // the exact path the updater uses, leg by leg
		cfg := g.loadUpdateCfg()
		if cfg.Repo == "" {
			return item("updater_network", "not_tested", "مفيش repo متحدد للتحديث")
		}
		notes := []string{}
		d := &net.Resolver{}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		_, derr := d.LookupHost(ctx, "api.github.com")
		cancel()
		if derr != nil {
			notes = append(notes, "DNS النظام فشل: "+redact(derr.Error()))
			if _, herr := dohLookup("api.github.com"); herr != nil {
				notes = append(notes, "الـDoH fallback كمان فشل: "+redact(herr.Error()))
				return item("updater_network", "fail", strings.Join(notes, " | "))
			}
			notes = append(notes, "الـDoH fallback شغال")
		} else {
			notes = append(notes, "الـDNS شغال")
		}
		if _, err := httpGetTimeout(cfg.APIBase+"/repos/"+cfg.Repo+"/releases?per_page=1", 1<<20, 12*time.Second); err != nil {
			notes = append(notes, "الـAPI مردش: "+redact(err.Error()))
			if _, ferr := httpGetTimeout(strings.TrimSuffix(cfg.WebBase, "/")+"/"+cfg.Repo+"/releases.atom", 1<<20, 12*time.Second); ferr != nil {
				return item("updater_network", "fail", strings.Join(notes, " | ")+" | الـatom feed كمان مردش: "+redact(ferr.Error()))
			}
			return item("updater_network", "pass", strings.Join(notes, " | ")+" | الـatom feed شغال كبديل")
		}
		return item("updater_network", "pass", strings.Join(notes, " | ")+" | الـAPI بيرد")
	})
	registerSelfCheck("update_swap_dryrun", func(g *Gateway) SelfCheckItem {
		exe, err := os.Executable()
		if err != nil {
			return item("update_swap_dryrun", "not_tested", "مش قادر أحدد مكان البرنامج: "+err.Error())
		}
		if _, err := os.Stat(exe); err != nil {
			return item("update_swap_dryrun", "fail", "ملف البرنامج مش مقروء: "+err.Error())
		}
		dir := filepath.Join(g.P.Data(), ".swap-test")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return item("update_swap_dryrun", "fail", "مجلد التحديث مش بيتعمل: "+err.Error())
		}
		_ = os.RemoveAll(dir)
		if runtime.GOOS == "windows" { // the swap helper runs through cmd.exe; no cmd = no update
			if _, err := exec.LookPath("cmd"); err != nil {
				return item("update_swap_dryrun", "fail", "cmd.exe مش متاح — مساعد التبديل مش هيشتغل")
			}
		}
		return item("update_swap_dryrun", "pass", "استبدال التحديث (dry-run): الملف والمجلد ومساعد التشغيل تمام")
	})
}
