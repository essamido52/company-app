package app

// Overnight additions (handoff21): twelve user-facing extras. Each one reads real
// runtime state or a real public source; nothing here is a canned list.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ---- 1) free-model discovery from OpenRouter's PUBLIC catalog (no key needed) ----

type freeModelCache struct {
	at     time.Time
	models []map[string]any
}

var freeModels struct {
	c freeModelCache
}

// freeModelsURL is the public OpenRouter catalog (no auth). A var so tests point it at a stub.
var freeModelsURL = "https://openrouter.ai/api/v1/models"

// handleFreeModels fetches https://openrouter.ai/api/v1/models (public, no auth),
// keeps only the true free tier (":free" ids), and caches the answer for 6 hours.
func (g *Gateway) handleFreeModels(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	c := freeModels.c
	g.mu.Unlock()
	if len(c.models) > 0 && time.Since(c.at) < 6*time.Hour {
		jsonOut(w, map[string]any{"source": "openrouter.ai/api/v1/models", "fetched_at": c.at.Format("15:04"), "count": len(c.models), "models": c.models, "cached": true})
		return
	}
	req, _ := http.NewRequest("GET", freeModelsURL, nil)
	req.Header.Set("User-Agent", "Zaynox-discovery")
	resp, err := g.client.Do(req)
	if err != nil {
		writeErr(w, 502, "مقدرتش أوصل لـ OpenRouter: "+redact(err.Error()))
		return
	}
	defer resp.Body.Close()
	var cat struct {
		Data []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Context int    `json:"context_length"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&cat); err != nil {
		writeErr(w, 502, "رد OpenRouter مش مفهوم")
		return
	}
	var out []map[string]any
	for _, m := range cat.Data {
		if strings.HasSuffix(m.ID, ":free") {
			out = append(out, map[string]any{"id": m.ID, "name": m.Name, "context": m.Context})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["context"].(int) > out[j]["context"].(int) })
	g.mu.Lock()
	freeModels.c = freeModelCache{time.Now(), out}
	g.mu.Unlock()
	jsonOut(w, map[string]any{"source": "openrouter.ai/api/v1/models", "fetched_at": time.Now().Format("15:04"), "count": len(out), "models": out, "total_catalog": len(cat.Data)})
}

// ---- 3) check every saved account in one shot ----

func (g *Gateway) handleCheckAllAccounts(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	g.mu.Lock()
	accs := append([]Account(nil), g.Accounts...)
	g.mu.Unlock()
	type row struct {
		ID       string `json:"id"`
		Label    string `json:"label"`
		Provider string `json:"provider"`
		OK       bool   `json:"ok"`
		Models   int    `json:"models"`
		Error    string `json:"error,omitempty"`
	}
	var rows []row
	for _, a := range accs {
		p, ok := g.provByID(a.Provider)
		if !ok {
			continue
		}
		r2 := row{ID: a.ID, Label: a.Label, Provider: a.Provider}
		if len(p.StaticModels) > 0 {
			r2.OK, r2.Models = true, len(p.StaticModels) // static-list providers need no discovery call
		} else if ids, err := g.fetchModels(p, a); err != nil {
			r2.Error = redact(err.Error())
		} else {
			r2.OK, r2.Models = true, len(ids)
		}
		rows = append(rows, r2)
	}
	jsonOut(w, map[string]any{"count": len(rows), "rows": rows})
}

// ---- 4+12) cooldown return times + recent routing decisions ----

func (g *Gateway) handleCooldowns(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	type item struct {
		Key   string `json:"key"`
		Until string `json:"until"`
	}
	var out []item
	now := g.now()
	for k, t := range g.cool {
		if t.After(now) {
			out = append(out, item{k, t.Format("15:04")})
		}
	}
	g.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Until < out[j].Until })
	jsonOut(w, map[string]any{"count": len(out), "items": out})
}

func (g *Gateway) handleRoutingRecent(w http.ResponseWriter, r *http.Request) {
	p := filepath.Join(g.P.Logs(), "gateway-"+g.now().Format("2006-01-02")+".jsonl")
	b, _ := os.ReadFile(p)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	type entry struct {
		Time, Requested, Result string
		Ms                      int64
		Attempts                []attemptLog
	}
	var out []entry
	for i := len(lines) - 1; i >= 0 && len(out) < 20; i-- {
		if lines[i] == "" {
			continue
		}
		var e struct {
			Time, Requested, Result string
			Ms                      int64        `json:"ms"`
			Attempts                []attemptLog `json:"attempts"`
		}
		if json.Unmarshal([]byte(lines[i]), &e) == nil {
			out = append(out, entry{e.Time, e.Requested, e.Result, e.Ms, e.Attempts})
		}
	}
	jsonOut(w, map[string]any{"count": len(out), "items": out})
}

// ---- 5) today's request count per provider (parsed from today's real log) ----

func (g *Gateway) handleUsageToday(w http.ResponseWriter, r *http.Request) {
	p := filepath.Join(g.P.Logs(), "gateway-"+g.now().Format("2006-01-02")+".jsonl")
	b, _ := os.ReadFile(p)
	perProv := map[string]int{}
	total := 0
	for _, ln := range strings.Split(string(b), "\n") {
		if ln == "" {
			continue
		}
		var e struct {
			Attempts []attemptLog `json:"attempts"`
		}
		if json.Unmarshal([]byte(ln), &e) != nil || len(e.Attempts) == 0 {
			continue
		}
		total++
		perProv[e.Attempts[len(e.Attempts)-1].Provider]++
	}
	jsonOut(w, map[string]any{"date": g.now().Format("2006-01-02"), "total": total, "per_provider": perProv})
}

// ---- 7) export a project chat as a readable markdown file ----

func (g *Gateway) handleChatExport(w http.ResponseWriter, r *http.Request) {
	proj := r.URL.Query().Get("project")
	if !g.okProject(w, proj) {
		return
	}
	rows, _ := g.Mem.DB.Query(`SELECT who,text,ts FROM chat_msgs WHERE project=? ORDER BY id`, proj)
	var sb strings.Builder
	sb.WriteString("# محادثة " + proj + "\n\n")
	n := 0
	if rows != nil {
		defer rows.Close()
		for rows.Next() {
			var who, text, ts string
			rows.Scan(&who, &text, &ts)
			name := "الشركة"
			if who == "user" || who == "owner" {
				name = "أنا"
			}
			sb.WriteString("**" + name + "** (" + ts + "):\n\n" + text + "\n\n---\n\n")
			n++
		}
	}
	// a project whose folder is missing is a normal state, not a server error: create the
	// folder and write, and if that is impossible say why in words the owner can act on
	dir := filepath.Join(g.P.Root, "projects", proj)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeErr(w, 400, "مجلد المشروع مش موجود ومش قادر أنشئه ("+proj+"): "+err.Error())
		return
	}
	out := filepath.Join(dir, "chat-export.md")
	if err := os.WriteFile(out, []byte(sb.String()), 0o644); err != nil {
		writeErr(w, 400, "مقدرتش أكتب ملف المحادثة في مجلد المشروع: "+err.Error())
		return
	}
	jsonOut(w, map[string]any{"path": out, "messages": n})
}

// ---- 8) export/import rules (core + every project) ----

func (g *Gateway) handleRulesExport(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"core": "", "projects": map[string]string{}}
	LoadRules(g.P.Root, "") // creates the core file on first use
	if b, err := os.ReadFile(filepath.Join(g.P.Root, "config", "rules", "core-rules.md")); err == nil {
		out["core"] = string(b)
	}
	ents, _ := os.ReadDir(filepath.Join(g.P.Root, "projects"))
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(g.P.Root, "projects", e.Name(), "rules.md")); err == nil {
			out["projects"].(map[string]string)[e.Name()] = string(b)
		}
	}
	if b, err := json.MarshalIndent(out, "", "  "); err == nil {
		p := filepath.Join(g.P.Data(), "rules-export.json")
		os.WriteFile(p, b, 0o644)
		out["path"] = p
	}
	jsonOut(w, out)
}

func (g *Gateway) handleRulesImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	var in struct {
		Core     *string           `json:"core"`
		Projects map[string]string `json:"projects"`
	}
	if r.ContentLength > 0 && !readJSONBody(w, r, &in) {
		return
	}
	if in.Core == nil && len(in.Projects) == 0 { // empty body or {}: import the last exported file
		b, err := os.ReadFile(filepath.Join(g.P.Data(), "rules-export.json"))
		if err != nil {
			writeErr(w, 400, "مفيش ملف rules-export.json، صدّر القواعد الأول")
			return
		}
		_ = json.Unmarshal(b, &in)
	}
	n := 0
	if in.Core != nil {
		os.MkdirAll(filepath.Join(g.P.Root, "config", "rules"), 0o755)
		if err := os.WriteFile(filepath.Join(g.P.Root, "config", "rules", "core-rules.md"), []byte(*in.Core), 0o644); err == nil {
			n++
		}
	}
	for proj, text := range in.Projects {
		if !validProjectName(proj) {
			continue
		}
		os.MkdirAll(filepath.Join(g.P.Root, "projects", proj), 0o755)
		if err := os.WriteFile(filepath.Join(g.P.Root, "projects", proj, "rules.md"), []byte(text), 0o644); err == nil {
			n++
		}
	}
	jsonOut(w, map[string]any{"imported": n})
}

// registerExtras wires the overnight additions.
func (g *Gateway) registerExtras(mux *http.ServeMux) {
	g.regAPI(mux, "/api/discover/free-models", g.handleFreeModels)
	g.regAPI(mux, "/api/accounts/check-all", g.handleCheckAllAccounts)
	g.regAPI(mux, "/api/cooldowns", g.handleCooldowns)
	g.regAPI(mux, "/api/routing/recent", g.handleRoutingRecent)
	g.regAPI(mux, "/api/usage/today", g.handleUsageToday)
	g.regAPI(mux, "/api/chat/export", g.handleChatExport)
	g.regAPI(mux, "/api/rules/export", g.handleRulesExport)
	g.regAPI(mux, "/api/rules/import", g.handleRulesImport)
	g.regAPI(mux, "/api/insights", g.handleInsights)
	g.regAPI(mux, "/api/decisions", g.handleDecisions)
	g.registerWave2(mux)
	g.registerStream2(mux)
	g.registerStream3(mux)
	g.registerStream4(mux)
	g.registerStream5(mux)
	g.registerSkillsLib(mux)
	g.registerSkillsUI(mux)
	g.registerStreamE(mux)
	g.registerF(mux)
	g.registerStreamD(mux)
	g.registerStreamC(mux)
	g.registerSkillsRank(mux)
	g.registerSkillsRisk(mux)
	g.registerChatSearch(mux)
	g.registerDocText(mux)
	g.registerRepoPack(mux)
	g.registerEventTrigger(mux)
	g.registerRecipes(mux)
	g.registerStuckDetect(mux)
	g.registerArchSplit(mux)
	g.registerRoleperm(mux)
	g.registerAutoapprove(mux)
	g.registerH4(mux)
	g.registerFeaturesUI(mux)
	g.registerScorecard(mux)
	g.registerDocsAr(mux)
	g.startTriggerWatch()
	g.registerCompress(mux)
}
